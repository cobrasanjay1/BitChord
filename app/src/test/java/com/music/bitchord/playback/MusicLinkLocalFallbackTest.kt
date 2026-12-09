package com.music.bitchord.playback

import com.music.bitchord.data.YtMusicRepository.SearchPage
import com.music.bitchord.data.model.SearchFilter
import com.music.bitchord.data.model.SearchResult
import com.music.bitchord.data.model.Song
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class MusicLinkLocalFallbackTest {
    private val appleSong = requireNotNull(
        MusicLinkUrl.parse("https://music.apple.com/us/album/the-album/1234?i=5678"),
    )
    private val source = MusicLinkMetadata("Original Song", "Primary Artist", album = "The Album", durationMs = 210_000)
    private val original = MusicLinkCandidate("Original001", source.title, source.primaryArtist, durationMs = 210_000)

    @Test
    fun appleSongLookupSelectsTheRequestedTrack() {
        val body = Json.parseToJsonElement(
            """
            {"results":[
                {"wrapperType":"collection","collectionId":1234,"collectionName":"The Album"},
                {"wrapperType":"track","kind":"music-video","trackId":5678,"trackName":"Music Video"},
                {"wrapperType":"track","kind":"song","trackId":5679,"trackName":"Other Song"},
                {"wrapperType":"track","kind":"song","trackId":5678,"trackName":"Original Song",
                 "artistName":"Primary Artist","collectionName":"The Album","trackTimeMillis":210000,
                 "releaseDate":"2018-02-03T12:00:00Z","artworkUrl100":"https://images.example/promo.jpg"}
            ]}
            """.trimIndent(),
        ).jsonObject

        assertEquals(source.copy(releaseYear = 2018), MusicLinkLocalFallback.parseApple(appleSong, body))
    }

    @Test
    fun appleAlbumLookupSelectsTheRequestedCollection() {
        val album = requireNotNull(MusicLinkUrl.parse("https://music.apple.com/us/album/the-album/1234"))
        val body = Json.parseToJsonElement(
            """
            {"results":[
                {"wrapperType":"track","kind":"song","trackId":5678,"collectionId":1234,
                 "collectionName":"Track's Album Field","artistName":"Track Artist"},
                {"wrapperType":"collection","collectionId":4321,"collectionName":"Other Album"},
                {"wrapperType":"collection","collectionId":1234,"collectionName":"The Album",
                 "artistName":"Primary Artist","releaseDate":"2018-02-03T12:00:00Z"}
            ]}
            """.trimIndent(),
        ).jsonObject

        assertEquals(
            MusicLinkMetadata("The Album", "Primary Artist", releaseYear = 2018),
            MusicLinkLocalFallback.parseApple(album, body),
        )
    }

    @Test
    fun missingAndMalformedAppleRowsReturnNoMetadata() {
        val payloads = listOf(
            """{}""",
            """{"results":{}}""",
            """{"results":[null,17,{"wrapperType":"track","kind":"song","trackId":5678,"trackName":[]}]}""",
            """{"results":[{"wrapperType":"track","kind":"song","trackId":5679,"trackName":"Other Song"}]}""",
        )
        for (payload in payloads) {
            assertNull(payload, MusicLinkLocalFallback.parseApple(appleSong, Json.parseToJsonElement(payload).jsonObject))
        }
    }

    @Test
    fun applePlaylistHasNoPublicLookup() {
        val playlist = requireNotNull(MusicLinkUrl.parse("https://music.apple.com/us/playlist/example/pl.u-example"))
        val body = Json.parseToJsonElement(
            """{"results":[{"wrapperType":"collection","collectionId":"pl.u-example","collectionName":"Example"}]}""",
        ).jsonObject

        assertNull(MusicLinkLocalFallback.parseApple(playlist, body))
    }

    @Test
    fun selectsTheUniqueOriginalRecordingAheadOfAlternatives() {
        val remix = original.copy(id = "TrackRemix1", title = "Original Song (Festival Remix)")
        val officialAudio = original.copy(version = "official_audio")
        val result = requireNotNull(MusicLinkLocalFallback.match("track", source, listOf(remix, officialAudio)))

        assertEquals("exact", result.outcome)
        assertEquals(original.id, result.matchId)
        assertEquals(listOf(original.id, remix.id), result.candidates.map { it.id })
        assertEquals(listOf("official_audio", "remix"), result.candidates.map { it.version })
    }

    @Test
    fun partialArtistDifferentTitleAndConflictingDurationStayManual() {
        val candidates = listOf(
            original.copy(primaryArtist = "Primary"),
            original.copy(title = "Original Song (Part II)"),
            original.copy(durationMs = 250_000),
        )
        for (candidate in candidates) {
            val result = requireNotNull(MusicLinkLocalFallback.match("track", source, listOf(candidate)))
            assertNull(candidate.toString(), result.matchId)
        }
    }

    @Test
    fun alternativesStayRankedForManualChoice() {
        val candidates = listOf(
            original.copy(id = "Live", title = "Original Song (Live at Wembley)"),
            original.copy(id = "Remix", title = "Original Song (Festival Remix)"),
            original.copy(id = "Cover", title = "Original Song (Cover)"),
            original.copy(id = "Acoustic", title = "Original Song (Acoustic)"),
            original.copy(id = "Video", version = "music_video"),
        )
        val result = requireNotNull(MusicLinkLocalFallback.match("track", source, candidates))

        assertNull(result.matchId)
        assertEquals(
            mapOf(
                "Live" to "live",
                "Remix" to "remix",
                "Cover" to "cover",
                "Acoustic" to "acoustic",
                "Video" to "music_video",
            ),
            result.candidates.associate { it.id to it.version },
        )
    }

    @Test
    fun sourceAndCandidateAgreeingOnALiveVersionStillRequiresManualChoice() {
        val liveTitle = "Original Song (Live at Wembley)"
        val result = requireNotNull(
            MusicLinkLocalFallback.match("track", source.copy(title = liveTitle), listOf(original.copy(title = liveTitle))),
        )

        assertNull(result.matchId)
        assertEquals("live", result.candidates.single().version)
    }

    @Test
    fun equallyCredibleRecordingsRemainAmbiguous() {
        val secondRecording = original.copy(id = "Original002")
        val result = requireNotNull(MusicLinkLocalFallback.match("track", source, listOf(original, secondRecording)))

        assertEquals("ambiguous", result.outcome)
        assertNull(result.matchId)
        assertEquals(setOf(original.id, secondRecording.id), result.candidates.map { it.id }.toSet())
    }

    @Test
    fun titleOnlySpotifyLookupPreservesShareCaptionForSearch() = runBlocking {
        val caption = "Original Song - Primary Artist"
        val link = requireNotNull(MusicLinkUrl.fromText("$caption\nhttps://open.spotify.com/track/11dFghVXANMlKmJXsNCbNl"))
        val song = Song(original.id, original.title, requireNotNull(original.primaryArtist), thumbnailUrl = null)
        val resolver = MusicLinkResolver(
            metadata = { MusicLinkMetadataReply(it.provider, it.kind, it.id, metadata = MusicLinkMetadata(source.title)) },
            match = { kind, metadata, candidates -> MusicLinkLocalFallback.match(kind, metadata, candidates) },
            search = { query, filter ->
                assertEquals(caption, query)
                if (filter == SearchFilter.ALL) SearchPage(listOf(SearchResult.Track(song)), null) else null
            },
            track = { error("Spotify must be searched") },
        )

        val destination = resolver.resolve(link) as MusicLinkDestination.Search
        assertEquals(caption, destination.query)
        assertEquals(listOf(SearchResult.Track(song)), destination.page?.rows)
    }
}
