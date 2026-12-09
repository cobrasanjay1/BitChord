package com.music.bitchord.playback

import android.app.SearchManager
import android.content.Intent
import android.net.Uri
import android.provider.MediaStore
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

/** What an intent from outside the app turned out to be asking for. */
internal sealed interface LinkRequest {
    data class Resolve(val link: MusicLinkUrl) : LinkRequest

    /**
     * Words rather than an id: "play Blinding Lights", or a shared search URL.
     *
     * [play] separates the two. A spoken request is an instruction — it should
     * start the best match, not leave a list on screen for someone whose phone
     * is in their pocket — while a search *link* is a page somebody meant to
     * show you.
     */
    data class Search(val query: String, val play: Boolean) : LinkRequest

    /** "Play music", with nothing said about what. */
    data object Resume : LinkRequest

    /**
     * An audio file another app asked to have played — "Open with" from a file
     * manager, a tapped attachment — by the `content://` or `file://` uri it
     * handed over. See [com.music.bitchord.data.LocalMediaRepository.songFromUri].
     */
    data class LocalFile(val uri: Uri) : LinkRequest
}

/**
 * Links and voice requests handed to BitChord from elsewhere on the device.
 *
 * The same relay [PlayerDeepLink] is, and for the same reason: what has to
 * happen — start a queue, push a page, run a search — is all inside
 * `BitChordApp`'s composition, which [MainActivity][com.music.bitchord.MainActivity]
 * has no handle on. The activity reads the intent, this holds the answer, and
 * the composition serves it once its controller and view model exist.
 *
 * Kept apart from [PlayerDeepLink] rather than folded into it because the two
 * are answered by different things at different times: opening the player is a
 * boolean the sheet reads, while this is a request that may take a network
 * round trip before anything happens on screen.
 */
internal object MusicLink {

    /**
     * Marks an intent as already read.
     *
     * MainActivity is `singleTask` and declares no `configChanges`, so a theme
     * or font-size change destroys and recreates it — with `getIntent()` still
     * returning the link that launched it. Without this, rotating the phone an
     * hour later would replay the shared song over whatever is playing.
     */
    private const val EXTRA_CONSUMED = "bitchord.linkConsumed"

    private val _pending = MutableStateFlow<LinkRequest?>(null)

    /** The outstanding request, or null. Cleared by [handled]. */
    val pending: StateFlow<LinkRequest?> = _pending.asStateFlow()

    /** Reads an incoming intent, and reports whether it carried a request. */
    fun consume(intent: Intent?): Boolean {
        if (intent == null || intent.getBooleanExtra(EXTRA_CONSUMED, false)) return false
        val request = when (intent.action) {
            // Only the audio filter in the manifest takes these two schemes, so
            // either one is a file to play rather than a link to look up.
            Intent.ACTION_VIEW -> intent.data?.let { uri ->
                when (uri.scheme) {
                    "content", "file" -> LinkRequest.LocalFile(uri)
                    else -> MusicLinkUrl.parse(uri.toString())?.let(LinkRequest::Resolve)
                }
            }
            Intent.ACTION_SEND -> sharedLink(intent)?.let(LinkRequest::Resolve)
            // The assistant's "play <something>". An empty query is the whole
            // point of the Resume case: "play music" names nothing, and the
            // useful answer is to carry on with what was already on.
            MediaStore.INTENT_ACTION_MEDIA_PLAY_FROM_SEARCH -> {
                val query = intent.getStringExtra(SearchManager.QUERY).orEmpty().trim()
                if (query.isEmpty()) LinkRequest.Resume else LinkRequest.Search(query, play = true)
            }
            else -> null
        } ?: return false
        intent.putExtra(EXTRA_CONSUMED, true)
        enqueue(request)
        return true
    }

    /** A music URL pasted into Search. Normal searches continue through the usual path. */
    fun submit(input: String): Boolean {
        val link = MusicLinkUrl.fromText(input) ?: return false
        enqueue(LinkRequest.Resolve(link))
        return true
    }

    private fun sharedLink(intent: Intent): MusicLinkUrl? {
        val text = intent.getCharSequenceExtra(Intent.EXTRA_TEXT)
        text?.let(MusicLinkUrl::fromText)?.let { return it }
        val clip = intent.clipData ?: return null
        for (index in 0 until clip.itemCount) {
            val item = clip.getItemAt(index)
            item.text?.let(MusicLinkUrl::fromText)?.let { return it }
            item.uri?.toString()?.let(MusicLinkUrl::parse)?.let { return it }
        }
        return null
    }

    private fun enqueue(request: LinkRequest) {
        _pending.update { active ->
            if (active is LinkRequest.Resolve && request is LinkRequest.Resolve && active.link.url == request.link.url) {
                active
            } else {
                request
            }
        }
    }

    /**
     * Called once the request has actually been acted on.
     *
     * By whoever acted, not by whoever set it — this object outlives the
     * composition, and a request left standing would be served again by the
     * next one, which is the shared song starting over on the first
     * configuration change.
     */
    fun handled(request: LinkRequest) {
        _pending.compareAndSet(request, null)
    }
}
