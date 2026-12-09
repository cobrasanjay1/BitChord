package com.music.bitchord.playback

import java.net.URI
import java.net.URLDecoder
import java.net.URLEncoder
import java.util.Locale

/** A provider URL accepted from an activity, Share, or the Search field. */
internal data class MusicLinkUrl(
    val provider: String,
    val kind: String,
    val id: String,
    val url: String,
    val hint: String? = null,
    val browseId: String? = null,
    val slugHint: String? = null,
) {
    companion object {
        private const val RESOLVER_HOST = "bitchord.in"
        private const val MAX_URL_LENGTH = 2048
        private const val MAX_HINT_LENGTH = 250
        private val urlInText = Regex("""(?:https?://|bitchord://)[^\s<>\"“”]+""", RegexOption.IGNORE_CASE)
        private val spotifyId = Regex("[A-Za-z0-9]{22}")
        private val spotifyLocale = Regex("intl-[a-zA-Z]{2}(-[a-zA-Z]{2})?")
        private val storefront = Regex("[a-zA-Z]{2}")
        private val appleId = Regex("[0-9]{1,20}")
        private val applePlaylistId = Regex("pl\\.[A-Za-z0-9_-]{1,125}")
        private val youtubeId = Regex("[A-Za-z0-9_-]{11}")
        private val youtubeBrowseId = Regex("[A-Za-z0-9_-]{1,128}")

        fun fromText(text: CharSequence): MusicLinkUrl? {
            for (match in urlInText.findAll(text)) {
                val candidate = match.value.trimEnd('.', ',', ';', '!', ')', ']', '}')
                val link = parse(candidate) ?: continue
                val caption = text.subSequence(0, match.range.first).lineSequence()
                    .map { it.trim().trimEnd('(', '[', '<') }.lastOrNull { it.isNotBlank() }.orEmpty()
                return link.copy(hint = link.hint ?: caption.searchHint())
            }
            return null
        }

        fun parse(input: String): MusicLinkUrl? {
            val uri = parseUri(input, MAX_URL_LENGTH * 4) ?: return null
            val scheme = uri.scheme?.lowercase(Locale.ROOT)
            val host = uri.host?.lowercase(Locale.ROOT) ?: return null
            val ownedResolver = scheme == "https" && host == RESOLVER_HOST && uri.rawPath == "/resolve"
            val customResolver = scheme == "bitchord" && host == "resolve" && uri.rawPath.orEmpty() in setOf("", "/")
            if (ownedResolver || customResolver) {
                if (uri.port != -1 && !(ownedResolver && uri.port == 443)) return null
                val source = uri.parameter("url")?.let(::external) ?: return null
                return source.copy(hint = uri.parameter("q")?.searchHint() ?: source.hint)
            }
            return external(input)
        }

        private fun external(input: String): MusicLinkUrl? {
            val uri = parseUri(input, MAX_URL_LENGTH) ?: return null
            val scheme = uri.scheme?.lowercase(Locale.ROOT)
            val defaultPort = when (scheme) {
                "http" -> 80
                "https" -> 443
                else -> return null
            }
            if (uri.port != -1 && uri.port != defaultPort) return null
            val path = uri.path.orEmpty().removePrefix("/").removeSuffix("/")
            val parts = path.split('/')
            if (parts.any { it == "." || it == ".." } || uri.rawPath.orEmpty().contains("%2f", ignoreCase = true)) {
                return null
            }
            val host = uri.host?.lowercase(Locale.ROOT) ?: return null
            return when (host) {
                "open.spotify.com" -> spotify(parts)
                "music.apple.com" -> apple(uri, parts)
                "music.youtube.com", "youtube.com", "www.youtube.com", "m.youtube.com", "youtu.be" ->
                    youtube(uri, host, parts)
                else -> null
            }
        }

        private fun spotify(parts: List<String>): MusicLinkUrl? {
            val first = parts.first()
            val resource = if (first == "embed" || spotifyLocale.matches(first)) parts.drop(1) else parts
            if (resource.size != 2 || resource[0] !in setOf("track", "album", "playlist")) return null
            val (kind, id) = resource
            if (!spotifyId.matches(id)) return null
            return MusicLinkUrl("spotify", kind, id, "https://open.spotify.com/$kind/$id")
        }

        private fun apple(uri: URI, segments: List<String>): MusicLinkUrl? {
            val region = segments.first().takeIf(storefront::matches)
            val country = region?.lowercase(Locale.ROOT) ?: "us"
            val parts = if (region == null) segments else segments.drop(1)
            if (parts.size !in 2..3 || parts.any(String::isBlank)) return null
            val id = parts.last()
            val sourceKind = parts[0]
            val trackId = uri.parameter("i")
            return when {
                sourceKind == "album" && appleId.matches(id) && trackId != null && appleId.matches(trackId) ->
                    MusicLinkUrl("apple_music", "track", trackId, "https://music.apple.com/$country/album/$id?i=$trackId")
                sourceKind == "song" && appleId.matches(id) -> MusicLinkUrl(
                    "apple_music", "track", id, "https://music.apple.com/$country/song/$id",
                    slugHint = if (parts.size == 3) parts[1].replace('-', ' ').searchHint() else null,
                )
                sourceKind == "album" && appleId.matches(id) && !uri.hasParameter("i") ->
                    MusicLinkUrl("apple_music", "album", id, "https://music.apple.com/$country/album/$id")
                sourceKind == "playlist" && applePlaylistId.matches(id) ->
                    MusicLinkUrl("apple_music", "playlist", id, "https://music.apple.com/$country/playlist/$id")
                else -> null
            }
        }

        private fun youtube(uri: URI, host: String, parts: List<String>): MusicLinkUrl? {
            if (host == "youtu.be") return parts.singleOrNull()?.let(::video)
            val list = uri.parameter("list")
            return when {
                parts == listOf("watch") -> {
                    val videos = uri.parameters("v")
                    if (videos.size > 1) return null
                    val id = uri.parameter("v")
                    if (id.isNullOrEmpty()) list?.let(::playlist) else video(id)
                }
                parts == listOf("playlist") -> list?.let(::playlist)
                parts.size == 2 && parts[0] in setOf("shorts", "embed", "v") -> video(parts[1])
                parts.size == 2 && parts[0] in setOf("channel", "browse") -> {
                    val (page, id) = parts
                    if (!youtubeBrowseId.matches(id)) return null
                    val kind = when {
                        page == "channel" || id.startsWith("UC") -> "artist"
                        id.startsWith("MPRE") -> "album"
                        else -> "playlist"
                    }
                    MusicLinkUrl("youtube_music", kind, id, "https://music.youtube.com/$page/$id", browseId = id)
                }
                parts == listOf("search") || parts == listOf("results") -> {
                    val query = (uri.parameter("q") ?: uri.parameter("search_query"))?.searchHint() ?: return null
                    val url = "https://music.youtube.com/search?q=${URLEncoder.encode(query, Charsets.UTF_8.name())}"
                    MusicLinkUrl("youtube_music", "search", query, url, hint = query)
                }
                else -> null
            }
        }

        private fun video(id: String): MusicLinkUrl? = id.takeIf(youtubeId::matches)?.let {
            MusicLinkUrl("youtube_music", "track", it, "https://music.youtube.com/watch?v=$it")
        }

        private fun playlist(list: String): MusicLinkUrl? {
            val id = list.removePrefix("VL")
            if (!youtubeBrowseId.matches(id)) return null
            val kind = if (id.startsWith("OLAK5uy_")) "album" else "playlist"
            return MusicLinkUrl("youtube_music", kind, id, "https://music.youtube.com/playlist?list=$id", browseId = "VL$id")
        }

        private fun parseUri(input: String, limit: Int): URI? {
            val text = input.trim()
            if (text.isEmpty() || text.length > limit || text.any { it.isISOControl() || it == '\\' }) return null
            return runCatching { URI(text) }.getOrNull()?.takeIf { !it.isOpaque && it.rawUserInfo == null }
        }

        private fun URI.parameters(name: String) = rawQuery.orEmpty().split('&')
            .filter { it.substringBefore('=') == name }

        private fun URI.hasParameter(name: String) = parameters(name).isNotEmpty()

        private fun URI.parameter(name: String): String? = parameters(name).singleOrNull()?.let { field ->
            runCatching { URLDecoder.decode(field.substringAfter('=', ""), Charsets.UTF_8.name()) }.getOrNull()
        }

        private fun String.searchHint() = trim().takeIf { hint ->
            hint.isNotEmpty() && hint.length <= MAX_HINT_LENGTH && hint.none(Char::isISOControl) &&
                !urlInText.containsMatchIn(hint) && hint.any(Char::isLetterOrDigit)
        }
    }
}
