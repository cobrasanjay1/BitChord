package com.music.bitchord.playback

import android.content.ClipData
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.music.bitchord.MainActivity
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class MusicLinkIntentTest {
    private val spotify = "https://open.spotify.com/track/11dFghVXANMlKmJXsNCbNl"
    private val apple = "https://music.apple.com/us/album/the-album/1234?i=5678"

    @After
    fun clearPendingLink() {
        MusicLink.pending.value?.let(MusicLink::handled)
    }

    @Test
    fun shareIntentDeliversLinkAndCaptionOnce() {
        val share = Intent(Intent.ACTION_SEND).setType("text/plain")
            .putExtra(Intent.EXTRA_TEXT, "Original Song Primary Artist\n$spotify")
        assertMainActivityHandles(share)
        assertTrue(MusicLink.consume(share))
        val request = MusicLink.pending.value as LinkRequest.Resolve
        assertEquals(spotify, request.link.url)
        assertEquals("Original Song Primary Artist", request.link.hint)
        assertFalse(MusicLink.consume(share))
    }

    @Test
    fun shareIntentAcceptsClipText() {
        val share = Intent(Intent.ACTION_SEND).setType("text/plain").apply {
            clipData = ClipData.newPlainText("Music link", apple)
        }
        assertTrue(MusicLink.consume(share))
        val request = MusicLink.pending.value as LinkRequest.Resolve
        assertEquals("apple_music", request.link.provider)
        assertEquals("5678", request.link.id)
    }

    @Test
    fun actionViewHandlesProviderAndBitChordUrls() {
        val owned = Uri.parse("https://bitchord.in/resolve").buildUpon()
            .appendQueryParameter("url", apple).build()
        val custom = Uri.parse("bitchord://resolve").buildUpon()
            .appendQueryParameter("url", spotify).build()
        listOf(Uri.parse(spotify), Uri.parse(apple), owned, custom, Uri.parse("https://music.youtube.com/watch?v=AbCdEfGhI12"))
            .forEach { uri ->
                val view = Intent(Intent.ACTION_VIEW, uri).addCategory(Intent.CATEGORY_BROWSABLE)
                assertMainActivityHandles(view)
                assertTrue(MusicLink.consume(view))
                assertTrue(MusicLink.pending.value is LinkRequest.Resolve)
            }
    }

    @Test
    fun duplicateLinksSharePendingRequestAndOldCompletionCannotClearNewerLink() {
        assertTrue(MusicLink.submit(spotify))
        val pending = requireNotNull(MusicLink.pending.value)
        assertTrue(MusicLink.submit("$spotify?si=another-share"))
        assertSame(pending, MusicLink.pending.value)

        assertTrue(MusicLink.consume(Intent(Intent.ACTION_VIEW, Uri.parse(apple))))
        MusicLink.handled(pending)
        assertEquals("apple_music", (MusicLink.pending.value as LinkRequest.Resolve).link.provider)
    }

    private fun assertMainActivityHandles(intent: Intent) {
        val app = InstrumentationRegistry.getInstrumentation().targetContext
        intent.setPackage(app.packageName)
        val handlers = app.packageManager.queryIntentActivities(intent, PackageManager.MATCH_DEFAULT_ONLY)
        assertTrue("No manifest handler for ${intent.action} ${intent.data}", handlers.any {
            it.activityInfo.name == MainActivity::class.java.name
        })
    }
}
