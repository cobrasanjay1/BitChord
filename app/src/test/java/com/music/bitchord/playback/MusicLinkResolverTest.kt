package com.music.bitchord.playback

import com.music.bitchord.data.YtMusicRepository.SearchPage
import com.music.bitchord.data.model.ArtistRef
import com.music.bitchord.data.model.BrowseItem
import com.music.bitchord.data.model.BrowseType
import com.music.bitchord.data.model.SearchFilter
import com.music.bitchord.data.model.SearchResult
import com.music.bitchord.data.model.Song
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test

class MusicLinkResolverTest {
    private val spotifyUrl = "https://open.spotify.com/track/11dFghVXANMlKmJXsNCbNl"
    private val spotify = requireNotNull(MusicLinkUrl.parse(spotifyUrl))
    private val youtube = requireNotNull(MusicLinkUrl.parse("https://music.youtube.com/watch?v=AbCdEfGhI12"))
    private val metadata = MusicLinkMetadata("Original Song", "Primary Artist", listOf("Guest"), "Album", 210_000)
    private val original = Song(
        videoId = "Original001",
        title = metadata.title,
        artist = "Primary Artist, Guest",
        thumbnailUrl = "https://i.ytimg.com/original.jpg",
        artists = listOf(ArtistRef("Primary Artist"), ArtistRef("Guest")),
        durationText = "3:30",
        albumName = "Album",
    )

    private fun reply(link: MusicLinkUrl = spotify, query: String = metadata.query()) =
        MusicLinkMetadataReply(link.provider, link.kind, link.id, query, metadata)

    @Test
    fun validatesAndNormalizesMusicProvidersAndResourceKinds() {
        assertEquals(spotify, MusicLinkUrl.parse("$spotifyUrl?si=tracking"))
        assertEquals(spotify, MusicLinkUrl.parse(spotifyUrl.replace("com/track", "com/intl-es/track")))
        assertEquals(youtube, MusicLinkUrl.parse("https://youtu.be/${youtube.id}?si=tracking"))
        val apple = requireNotNull(MusicLinkUrl.parse("https://music.apple.com/us/album/the-album/1234?i=5678&l=en"))
        assertEquals("apple_music", apple.provider)
        assertEquals("track", apple.kind)
        assertEquals("5678", apple.id)
        assertEquals("https://music.apple.com/us/album/1234?i=5678", apple.url)
        assertEquals("album", MusicLinkUrl.parse("https://music.apple.com/us/album/the-album/1234")?.kind)
        assertEquals("playlist", MusicLinkUrl.parse("https://music.apple.com/in/playlist/collection/pl.u-123")?.kind)
        assertEquals("VLOLAK5uy_album", MusicLinkUrl.parse("https://music.youtube.com/playlist?list=OLAK5uy_album")?.browseId)
        assertEquals("Artist & Guest", MusicLinkUrl.parse("https://music.youtube.com/search?q=Artist%20%26%20Guest")?.id)
    }

    @Test
    fun rejectsInvalidAndUnsupportedUrls() {
        listOf(
            "not a URL",
            "https://open.spotify.com.evil.example/track/${spotify.id}",
            "https://untrusted@open.spotify.com/track/${spotify.id}",
            "https://open.spotify.com/episode/${spotify.id}",
            "https://open.spotify.com/track/short",
            "https://music.apple.com/us/album/name/1234?i=invalid",
            "https://music.youtube.com/watch?v=bad&list=PLvalid",
            "https://bitchord.in/resolve?url=https%3A%2F%2Fexample.com%2Ftrack",
            "bitchord://party/ABC123",
        ).forEach { url -> assertNull(url, MusicLinkUrl.parse(url)) }
    }

    @Test
    fun readsWrappedUrlsAndTheTitleInSharedText() {
        val wrapped = "?url=https%3A%2F%2Fopen.spotify.com%2Ftrack%2F${spotify.id}&q=Original+Song+Primary+Artist"
        assertEquals(spotify.copy(hint = metadata.query()), MusicLinkUrl.parse("https://bitchord.in/resolve$wrapped"))
        assertEquals(spotify.copy(hint = metadata.query()), MusicLinkUrl.parse("bitchord://resolve$wrapped"))
        assertEquals(
            spotify.copy(hint = metadata.query()),
            MusicLinkUrl.fromText("https://example.com/\n${metadata.query()}\n($spotifyUrl?si=tracking)."),
        )
    }

    @Test
    fun exactMatchHandsOffTheNativeTrackAndKeepsItsSearchFallback() = runBlocking {
        val resolver = MusicLinkResolver(
            metadata = { reply() },
            match = { kind, source, candidates ->
                assertEquals("track", kind)
                assertSame(metadata, source)
                assertEquals(
                    MusicLinkCandidate(original.videoId, original.title, "Primary Artist", listOf("Guest"), "Album", 210_000),
                    candidates.single(),
                )
                MusicLinkMatch("exact", original.videoId)
            },
            search = { query, filter ->
                assertEquals(metadata.query(), query)
                if (filter == SearchFilter.ALL) SearchPage(listOf(SearchResult.TopTrack(original)), null) else null
            },
            track = { error("Spotify must be searched") },
        )
        val result = resolver.resolve(spotify) as MusicLinkDestination.Track
        assertSame(original, result.song)
        assertEquals(metadata.query(), result.fallback.query)
    }

    @Test
    fun ambiguousVersionsStayInSearchWithTheOriginalQuery() = runBlocking {
        val video = original.copy(videoId = "MusicVideo1")
        val remix = original.copy(videoId = "TrackRemix1", title = "Original Song (Remix)")
        val resolver = MusicLinkResolver(
            metadata = { reply() },
            match = { _, _, candidates ->
                assertEquals("music_video", candidates.single { it.id == video.videoId }.version)
                MusicLinkMatch("ambiguous", candidates = listOf(
                    ScoredMusicLinkCandidate(original.videoId, 96, "original"),
                    ScoredMusicLinkCandidate(remix.videoId, 94, "remix"),
                    ScoredMusicLinkCandidate(video.videoId, 90, "music_video"),
                ))
            },
            search = { query, filter ->
                assertEquals(metadata.query(), query)
                SearchPage(
                    when (filter) {
                        SearchFilter.ALL -> listOf(SearchResult.Track(video), SearchResult.Track(original))
                        SearchFilter.SONGS -> listOf(SearchResult.Track(remix))
                        SearchFilter.VIDEOS -> listOf(SearchResult.Track(video))
                        else -> emptyList()
                    },
                    "more".takeIf { filter == SearchFilter.ALL },
                )
            },
            track = { null },
        )
        val result = resolver.resolve(spotify) as MusicLinkDestination.Search
        assertEquals(metadata.query(), result.query)
        assertEquals(listOf(original, remix, video).map(SearchResult::Track), result.page?.rows)
        assertEquals("more", result.page?.continuation)
        assertEquals("remix", result.versions[remix.videoId])
    }

    @Test
    fun albumMatchOpensTheExistingYouTubeMusicDetail() = runBlocking {
        val album = BrowseItem("MPREb_album", "Album", "Album • Primary Artist • 2020", null, BrowseType.ALBUM)
        val link = requireNotNull(MusicLinkUrl.parse("https://music.apple.com/us/album/album/1234"))
        val resolver = MusicLinkResolver(
            metadata = { reply(link, "Album Primary Artist") },
            match = { kind, _, candidates ->
                assertEquals("album", kind)
                assertEquals(album.browseId, candidates.single().id)
                assertEquals("Primary Artist", candidates.single().primaryArtist)
                MusicLinkMatch("exact", album.browseId)
            },
            search = { _, _ -> SearchPage(listOf(SearchResult.Browse(album)), null) },
            track = { null },
        )
        assertEquals(MusicLinkDestination.Page(album.browseId, album), resolver.resolve(link))
    }

    @Test
    fun nativeYouTubeTrackDoesNotNeedTheResolverApi() = runBlocking {
        val song = original.copy(videoId = youtube.id)
        val resolver = MusicLinkResolver(
            metadata = { error("native ID should already resolve") },
            match = { _, _, _ -> error("native ID does not need a candidate match") },
            search = { _, _ -> null },
            track = { id -> song.takeIf { it.videoId == id } },
        )
        val result = resolver.resolve(youtube) as MusicLinkDestination.Track
        assertSame(song, result.song)
        assertEquals(metadata.query(), result.fallback.query)
    }

    @Test
    fun removedYouTubeTrackOpensSearchAndDoesNotRetryItsIdAsAnExactMatch() = runBlocking {
        val removed = original.copy(videoId = youtube.id)
        val resolver = MusicLinkResolver(
            metadata = { reply(youtube) },
            match = { _, _, _ -> MusicLinkMatch("exact", removed.videoId) },
            search = { _, _ -> SearchPage(listOf(SearchResult.Track(removed)), null) },
            track = { null },
        )
        val result = resolver.resolve(youtube) as MusicLinkDestination.Search
        assertEquals(metadata.query(), result.query)
    }

    @Test
    fun noResultsKeepTheProviderQuery() = runBlocking {
        val resolver = MusicLinkResolver(
            metadata = { reply() },
            match = { _, _, _ -> error("there are no candidates to score") },
            search = { _, _ -> SearchPage(emptyList(), null) },
            track = { null },
        )
        val result = resolver.resolve(spotify) as MusicLinkDestination.Search
        assertEquals(metadata.query(), result.query)
        assertEquals(emptyList<SearchResult>(), result.page?.rows)
    }

    @Test
    fun networkAndMetadataFailuresKeepAnyAvailableSearchWords() = runBlocking {
        val resolver = MusicLinkResolver(
            metadata = { null },
            match = { _, _, _ -> error("metadata is unavailable") },
            search = { query, _ ->
                assertEquals(metadata.query(), query)
                null
            },
            track = { null },
        )
        assertEquals(MusicLinkDestination.Search(metadata.query()), resolver.resolve(spotify.copy(hint = metadata.query())))
        assertEquals(MusicLinkDestination.Search(""), resolver.resolve(spotify))
    }
}
