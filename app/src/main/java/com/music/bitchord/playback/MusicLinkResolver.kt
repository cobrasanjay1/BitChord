package com.music.bitchord.playback

import com.music.bitchord.BuildConfig
import com.music.bitchord.data.DebugLog
import com.music.bitchord.data.Http
import com.music.bitchord.data.YtMusicRepository
import com.music.bitchord.data.YtMusicRepository.SearchPage
import com.music.bitchord.data.model.BrowseItem
import com.music.bitchord.data.model.BrowseType
import com.music.bitchord.data.model.SearchFilter
import com.music.bitchord.data.model.SearchResult
import com.music.bitchord.data.model.Song
import com.music.bitchord.data.model.durationMillis
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.runInterruptible
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.Json
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.IOException
import java.util.concurrent.TimeUnit

internal sealed interface MusicLinkDestination {
    data class Track(val song: Song, val fallback: Search) : MusicLinkDestination

    data class Page(val browseId: String, val item: BrowseItem? = null) : MusicLinkDestination

    data class Search(
        val query: String,
        val page: SearchPage? = null,
        val versions: Map<String, String> = emptyMap(),
        val filter: SearchFilter = SearchFilter.ALL,
    ) : MusicLinkDestination
}

/** Resolves identities and ranking before the activity touches navigation or the player. */
internal class MusicLinkResolver(
    private val metadata: suspend (MusicLinkUrl) -> MusicLinkMetadataReply?,
    private val match: suspend (String, MusicLinkMetadata, List<MusicLinkCandidate>) -> MusicLinkMatch?,
    private val search: suspend (String, SearchFilter) -> SearchPage?,
    private val track: suspend (String) -> Song?,
) {
    suspend fun resolve(link: MusicLinkUrl): MusicLinkDestination {
        if (link.provider == "youtube_music") {
            link.browseId?.let { return MusicLinkDestination.Page(it) }
            if (link.kind == "search") return MusicLinkDestination.Search(link.id)
            withTimeoutOrNull(ENGINE_TIMEOUT_MS) { track(link.id) }?.let { song ->
                val query = listOf(song.title, song.artists.firstOrNull()?.name ?: song.artist)
                    .filter(String::isNotBlank).joinToString(" ")
                return MusicLinkDestination.Track(song, MusicLinkDestination.Search(query))
            }
        }

        val reply = metadata(link)
        val source = reply?.metadata?.takeIf { it.title.isNotBlank() }
        val sourceQuery = reply?.query?.takeIf(String::isNotBlank) ?: source?.query()
        val hintWithContext = link.hint?.takeIf { hint ->
            sourceQuery == null || source?.primaryArtist.isNullOrBlank() &&
                hint.length > sourceQuery.length && hint.contains(sourceQuery, ignoreCase = true)
        }
        val query = hintWithContext ?: sourceQuery ?: link.slugHint.orEmpty()
        if (query.isBlank()) return MusicLinkDestination.Search("")

        val filters = when (link.kind) {
            "track" -> listOf(SearchFilter.ALL, SearchFilter.SONGS, SearchFilter.VIDEOS)
            "album" -> listOf(SearchFilter.ALL, SearchFilter.ALBUMS)
            "playlist" -> listOf(SearchFilter.ALL, SearchFilter.PLAYLISTS)
            else -> listOf(SearchFilter.ALL)
        }
        val pages = coroutineScope {
            filters.map { filter -> async { withTimeoutOrNull(ENGINE_TIMEOUT_MS) { search(query, filter) } } }.awaitAll()
        }
        val videos = pages.getOrNull(filters.indexOf(SearchFilter.VIDEOS))?.rows.orEmpty()
            .mapNotNull { (it as? SearchResult.Track)?.song?.videoId }.toSet()
        val rows = pages.filterNotNull().flatMap(SearchPage::rows)
            .map { if (it is SearchResult.TopTrack) SearchResult.Track(it.song) else it }
            .distinctBy(::rowId)
        val candidates = rows.mapNotNull { candidate(it, link.kind, videos) }.let { picks ->
            val (videoRows, otherRows) = picks.partition { it.version == "music_video" }
            (otherRows.take(30) + videoRows.take(10) + otherRows.drop(30) + videoRows.drop(10)).take(MAX_CANDIDATES)
        }
        val ranking = source?.let { if (candidates.isNotEmpty()) match(link.kind, it, candidates) else null }
        val positions = ranking?.candidates.orEmpty().mapIndexed { index, row -> row.id to index }.toMap()
        val ordered = rows.sortedBy { positions[rowId(it)] ?: Int.MAX_VALUE }
        val versions = videos.associateWith { "music_video" } +
            ranking?.candidates.orEmpty().associate { it.id to it.version }
        val typedPage = pages.getOrNull(1)?.takeIf { link.kind == "album" || link.kind == "playlist" }
        val visibleRows = if (typedPage == null) ordered else ordered.filter { candidate(it, link.kind, videos) != null }
        val searchDestination = MusicLinkDestination.Search(
            query = query,
            page = if (pages.any { it != null }) SearchPage(visibleRows, (typedPage ?: pages.firstOrNull())?.continuation) else null,
            versions = versions,
            filter = if (typedPage != null) filters[1] else SearchFilter.ALL,
        )
        val exact = ranking?.matchId?.takeIf { ranking.outcome == "exact" }
            ?.let { id -> rows.firstOrNull { rowId(it) == id && candidates.any { it.id == id } } }
        return when {
            exact is SearchResult.Track && (link.provider != "youtube_music" || exact.song.videoId != link.id) ->
                MusicLinkDestination.Track(exact.song, searchDestination)
            exact is SearchResult.Browse -> MusicLinkDestination.Page(exact.item.browseId, exact.item)
            else -> searchDestination
        }
    }

    private fun rowId(row: SearchResult): String = when (row) {
        is SearchResult.Track -> row.song.videoId
        is SearchResult.TopTrack -> row.song.videoId
        is SearchResult.Browse -> row.item.browseId
    }

    private fun candidate(row: SearchResult, kind: String, videos: Set<String>): MusicLinkCandidate? = when {
        row is SearchResult.Track && kind == "track" -> with(row.song) {
            MusicLinkCandidate(
                id = videoId,
                title = title,
                primaryArtist = (artists.firstOrNull()?.name ?: artist).takeIf(String::isNotBlank),
                featuredArtists = artists.drop(1).map { it.name },
                album = albumName,
                durationMs = durationMillis().takeIf { it > 0 },
                version = "music_video".takeIf { isVideo || videoId in videos },
            )
        }
        row is SearchResult.Browse &&
            (row.item.type == BrowseType.ALBUM && kind == "album" ||
                row.item.type == BrowseType.PLAYLIST && kind == "playlist") -> with(row.item) {
            val byline = subtitle.split('•', '·').map(String::trim).filter(String::isNotEmpty)
            val artist = byline.firstOrNull { it.lowercase() !in setOf("album", "single", "ep", "playlist") &&
                !it.first().isDigit() }
            MusicLinkCandidate(id = browseId, title = title, primaryArtist = artist)
        }
        else -> null
    }

    companion object {
        private const val MAX_CANDIDATES = 40
        private const val ENGINE_TIMEOUT_MS = 8_000L

        val shared = MusicLinkResolver(
            metadata = { link -> MusicLinkApi.metadata(link) ?: MusicLinkLocalFallback.metadata(link) },
            match = { kind, source, candidates ->
                MusicLinkApi.match(kind, source, candidates) ?: MusicLinkLocalFallback.match(kind, source, candidates)
            },
            search = { query, filter -> YtMusicRepository.searchPage(query, filter).getOrNull() },
            track = { id -> YtMusicRepository.trackLinks(id).getOrNull() },
        )
    }
}

@Serializable
internal data class MusicLinkMetadataReply(
    val provider: String,
    val kind: String,
    val id: String,
    val query: String = "",
    val metadata: MusicLinkMetadata? = null,
)

@Serializable
internal data class MusicLinkMetadata(
    val title: String,
    val primaryArtist: String? = null,
    val featuredArtists: List<String> = emptyList(),
    val album: String? = null,
    val durationMs: Long? = null,
    val releaseYear: Int? = null,
    val isrc: String? = null,
    val artworkUrl: String? = null,
    val version: String? = null,
) {
    fun query() = listOfNotNull(title, primaryArtist).filter(String::isNotBlank).joinToString(" ")
}

@Serializable
internal data class MusicLinkCandidate(
    val id: String,
    val title: String,
    val primaryArtist: String? = null,
    val featuredArtists: List<String> = emptyList(),
    val album: String? = null,
    val durationMs: Long? = null,
    val version: String? = null,
)

@Serializable
internal data class MusicLinkMatch(
    val outcome: String,
    val matchId: String? = null,
    val candidates: List<ScoredMusicLinkCandidate> = emptyList(),
)

@Serializable
internal data class ScoredMusicLinkCandidate(val id: String, val score: Int, val version: String)

private object MusicLinkApi {
    private val json = Json { ignoreUnknownKeys = true; explicitNulls = false }
    private val client = Http.transportClient.newBuilder()
        .callTimeout(11, TimeUnit.SECONDS)
        .followRedirects(false)
        .build()
    private val jsonType = "application/json".toMediaType()
    private const val TAG = "MusicLinkResolver"

    @Serializable
    private data class MetadataRequest(val url: String)

    @Serializable
    private data class MatchRequest(val kind: String, val metadata: MusicLinkMetadata, val candidates: List<MusicLinkCandidate>)

    suspend fun metadata(link: MusicLinkUrl): MusicLinkMetadataReply? =
        post<MetadataRequest, MusicLinkMetadataReply>("resolve", MetadataRequest(link.url))
            ?.takeIf { it.provider == link.provider && it.kind == link.kind && it.id == link.id }

    suspend fun match(kind: String, metadata: MusicLinkMetadata, candidates: List<MusicLinkCandidate>): MusicLinkMatch? =
        post("resolve/match", MatchRequest(kind, metadata, candidates))

    private suspend inline fun <reified Input, reified Output> post(path: String, input: Input): Output? {
        val url = "${BuildConfig.MUSIC_RESOLVER_API_URL}/api/$path".toHttpUrlOrNull() ?: return null
        val request = Request.Builder().url(url)
            .post(json.encodeToString(input).toRequestBody(jsonType))
            .build()
        return try {
            runInterruptible(Dispatchers.IO) {
                client.newCall(request).execute().use { response ->
                    if (response.isSuccessful) {
                        response.body?.string()?.let { json.decodeFromString<Output>(it) }
                    } else {
                        DebugLog.w(TAG, "$path returned HTTP ${response.code}")
                        null
                    }
                }
            }
        } catch (_: IOException) {
            DebugLog.w(TAG, "$path network request failed")
            null
        } catch (_: SerializationException) {
            DebugLog.w(TAG, "$path returned an invalid response")
            null
        }
    }
}
