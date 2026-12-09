package com.music.bitchord.playback

import com.music.bitchord.data.DebugLog
import com.music.bitchord.data.Http
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runInterruptible
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.longOrNull
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.Request
import java.io.IOException
import java.text.Normalizer
import java.util.Locale
import java.util.concurrent.TimeUnit

/** Looks up catalog text and ranks YouTube Music candidates when the resolver API is unavailable. */
internal object MusicLinkLocalFallback {
    private const val TAG = "MusicLinkFallback"
    private const val MAX_RESPONSE_BYTES = 256 * 1024L
    private const val MAX_DURATION_DELTA_MS = 12_000L
    private const val AMBIGUITY_GAP = 5

    private val appleLookup = "https://itunes.apple.com/lookup".toHttpUrl()
    private val spotifyOEmbed = "https://open.spotify.com/oembed".toHttpUrl()
    private val client = Http.transportClient.newBuilder()
        .callTimeout(6, TimeUnit.SECONDS)
        .followRedirects(false)
        .build()

    suspend fun metadata(link: MusicLinkUrl): MusicLinkMetadataReply? {
        val found = when (link.provider) {
            "apple_music" -> apple(link)
            "spotify" -> spotify(link)
            else -> null
        } ?: return null
        return MusicLinkMetadataReply(link.provider, link.kind, link.id, metadata = found)
    }

    private suspend fun apple(link: MusicLinkUrl): MusicLinkMetadata? {
        if (link.kind != "track" && link.kind != "album") return null
        val country = link.url.toHttpUrlOrNull()?.pathSegments?.firstOrNull()?.takeIf { it.length == 2 } ?: "us"
        val url = appleLookup.newBuilder()
            .addQueryParameter("id", link.id)
            .addQueryParameter("country", country)
            .build()
        return getJson(url)?.let { parseApple(link, it) }
    }

    fun parseApple(link: MusicLinkUrl, body: JsonObject): MusicLinkMetadata? {
        val results = body["results"] as? JsonArray ?: return null
        val isTrack = link.kind == "track"
        for (row in results) {
            val item = row as? JsonObject ?: continue
            val title = when {
                isTrack && item.text("wrapperType") == "track" && item.text("kind") == "song" &&
                    item.value("trackId") == link.id -> item.text("trackName")
                link.kind == "album" && item.text("wrapperType") == "collection" &&
                    item.value("collectionId") == link.id -> item.text("collectionName")
                else -> null
            } ?: continue
            val duration = (item["trackTimeMillis"] as? JsonPrimitive)?.longOrNull?.takeIf { it > 0 }
            return MusicLinkMetadata(
                title = title,
                primaryArtist = item.text("artistName"),
                album = if (isTrack) item.text("collectionName") else null,
                durationMs = duration.takeIf { isTrack },
                releaseYear = item.text("releaseDate")?.take(4)?.toIntOrNull(),
            )
        }
        return null
    }

    private suspend fun spotify(link: MusicLinkUrl): MusicLinkMetadata? {
        val url = spotifyOEmbed.newBuilder().addQueryParameter("url", link.url).build()
        val title = getJson(url)?.text("title") ?: return null
        return MusicLinkMetadata(title = title)
    }

    private suspend fun getJson(url: HttpUrl): JsonObject? = try {
        runInterruptible(Dispatchers.IO) {
            val request = Request.Builder().url(url).header("Accept", "application/json").build()
            client.newCall(request).execute().use { response ->
                if (response.isSuccessful) {
                    val body = response.peekBody(MAX_RESPONSE_BYTES + 1)
                    if (body.contentLength() > MAX_RESPONSE_BYTES) return@use null
                    Json.parseToJsonElement(body.string()) as? JsonObject
                } else {
                    DebugLog.w(TAG, "${url.host} returned HTTP ${response.code}")
                    null
                }
            }
        }
    } catch (_: IOException) {
        DebugLog.w(TAG, "${url.host} network request failed")
        null
    } catch (_: IllegalArgumentException) {
        DebugLog.w(TAG, "${url.host} returned an invalid response")
        null
    }

    private fun JsonObject.value(key: String): String? = (this[key] as? JsonPrimitive)?.contentOrNull

    private fun JsonObject.text(key: String): String? =
        (this[key] as? JsonPrimitive)?.takeIf { it.isString }?.contentOrNull?.trim()?.takeIf(String::isNotBlank)

    private data class Ranked(val row: ScoredMusicLinkCandidate, val eligible: Boolean)

    fun match(kind: String, source: MusicLinkMetadata, candidates: List<MusicLinkCandidate>): MusicLinkMatch? {
        val sourceTitle = titleKey(source.title)
        val sourceArtist = artistKey(source.primaryArtist)
        val originalTrack = kind == "track" && versionOf(source.title, source.album, source.version) in AUDIO_VERSIONS
        val ranked = candidates.map { candidate ->
            val title = titleKey(candidate.title)
            val sameTitle = title.isNotEmpty() && title == sourceTitle
            val sameArtist = sourceArtist.isNotEmpty() && sourceArtist == artistKey(candidate.primaryArtist)
            val delta = durationDelta(source.durationMs, candidate.durationMs)
            val version = versionOf(candidate.title, candidate.album, candidate.version)
            val titleScore = when {
                sameTitle -> 60
                title.isNotEmpty() && sourceTitle.isNotEmpty() &&
                    (" $title ".contains(" $sourceTitle ") || " $sourceTitle ".contains(" $title ")) -> 35
                else -> 0
            }
            val durationScore = when {
                delta == null -> 0
                delta <= 3_000 -> 10
                delta <= MAX_DURATION_DELTA_MS -> 5
                else -> -20
            }
            val score = titleScore + (if (sameArtist) 30 else 0) + durationScore -
                (if (version in AUDIO_VERSIONS) 0 else 25)
            val eligible = originalTrack && sameTitle && sameArtist && version in AUDIO_VERSIONS &&
                (delta == null || delta <= MAX_DURATION_DELTA_MS)
            Ranked(ScoredMusicLinkCandidate(candidate.id, score.coerceAtLeast(0), version), eligible)
        }.sortedByDescending { it.row.score }.distinctBy { it.row.id }
        val best = ranked.firstOrNull() ?: return null
        val tied = best.eligible && ranked.drop(1).any { it.eligible && best.row.score - it.row.score <= AMBIGUITY_GAP }
        val outcome = when {
            tied -> "ambiguous"
            best.eligible -> "exact"
            else -> "fallback"
        }
        return MusicLinkMatch(outcome, best.row.id.takeIf { outcome == "exact" }, ranked.map { it.row })
    }

    private fun durationDelta(left: Long?, right: Long?): Long? {
        if (left == null || right == null || left <= 0 || right <= 0) return null
        return maxOf(left, right) - minOf(left, right)
    }

    private fun normalize(text: String): String =
        Normalizer.normalize(text, Normalizer.Form.NFKC).lowercase(Locale.ROOT).replace(NON_WORD, " ").trim()

    private fun titleKey(title: String): String = normalize(title).replace(OFFICIAL_AUDIO_SUFFIX, "")

    private fun artistKey(artist: String?): String =
        normalize(artist.orEmpty()).takeUnless { it in UNKNOWN_ARTISTS }.orEmpty()

    private fun versionOf(title: String, album: String?, version: String?): String {
        val titleWords = normalize(title)
        val labels = sequenceOf(title, album.orEmpty()).flatMap { VERSION_LABEL.findAll(it) }
            .map { normalize(it.value) } + sequenceOf(titleWords, normalize(album.orEmpty()))
            .mapNotNull { BARE_VERSION.find(" $it")?.value }
        val alternate = labels.firstNotNullOfOrNull { label ->
            VERSION_MARKERS.firstOrNull { (_, marker) -> marker.containsMatchIn(label) }?.first
        }
        return alternate ?: version?.takeUnless { it == "original" } ?: when {
            VIDEO_SUFFIX.containsMatchIn(titleWords) -> "music_video"
            OFFICIAL_AUDIO_SUFFIX.containsMatchIn(titleWords) -> "official_audio"
            else -> "original"
        }
    }

    private val NON_WORD = Regex("""[^\p{L}\p{N}\p{M}]+""")
    private val OFFICIAL_AUDIO_SUFFIX = Regex(""" official (?:music )?audio$""")
    private val VIDEO_SUFFIX = Regex(""" (?:official (?:music )?video|music video|lyric video|visualizer)$""")
    private val VERSION_LABEL = Regex("""\([^()]*\)|\[[^\[\]]*\]|\s[-–—|]\s+[^–—|]+$""")
    private val BARE_VERSION = Regex(""" (?:live(?: (?:at|from|in) .+)?|remix|cover|acoustic|unplugged|instrumental|karaoke|demo)$""")
    private val VERSION_MARKERS = listOf(
        "live" to Regex("""\b(?:live|in concert)\b"""),
        "remix" to Regex("""\b(?:remix|rmx|mashup)\b"""),
        "cover" to Regex("""\bcover\b"""),
        "acoustic" to Regex("""\b(?:acoustic|unplugged)\b"""),
        "other" to Regex("""\b(?:instrumental|karaoke|demo|sped up|slowed|remaster(?:ed)?|radio edit|extended mix)\b"""),
    )
    private val AUDIO_VERSIONS = setOf("original", "official_audio")
    private val UNKNOWN_ARTISTS = setOf("unknown", "unknown artist", "various artists")
}
