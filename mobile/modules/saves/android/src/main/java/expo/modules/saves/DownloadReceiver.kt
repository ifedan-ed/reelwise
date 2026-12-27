package expo.modules.saves

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.util.Log
import kotlin.concurrent.thread

// A part has come in (or failed): the next one is asked for, with the app
// closed too.
class DownloadReceiver : BroadcastReceiver() {
  override fun onReceive(context: Context, intent: Intent) {
    val pending = goAsync()
    thread(name = "saves") {
      try {
        Saves.settle(context.applicationContext)
      } catch (e: Exception) {
        Log.w("Saves", "going on with a saved copy failed; the app does it when it opens", e)
      } finally {
        pending.finish()
      }
    }
  }
}
