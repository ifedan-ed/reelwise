package expo.modules.saves

import android.content.Context
import expo.modules.kotlin.exception.Exceptions
import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition

// The bridge to Saves. Each call works on files, off the UI thread.
class SavesModule : Module() {
  private val context: Context
    get() = appContext.reactContext?.applicationContext ?: throw Exceptions.ReactContextLost()

  override fun definition() = ModuleDefinition {
    Name("Saves")
    AsyncFunction("list") { Saves.list(context) }
    AsyncFunction("start") { id: String, title: String, url: String, parts: Int, ext: String, headers: Map<String, String>, meta: String ->
      Saves.start(context, id, title, url, parts, ext, headers, meta)
    }
    AsyncFunction("resume") { id: String, url: String?, headers: Map<String, String>? -> Saves.resume(context, id, url, headers) }
    AsyncFunction("fail") { id: String, reason: String -> Saves.fail(context, id, reason) }
    AsyncFunction("remove") { id: String -> Saves.remove(context, id) }
    AsyncFunction("write") { id: String, name: String, text: String -> Saves.write(context, id, name, text) }
    AsyncFunction("fetch") { id: String, name: String, url: String, headers: Map<String, String> -> Saves.fetch(context, id, name, url, headers) }
    AsyncFunction("free") { Saves.free(context) }
    AsyncFunction("mobileData") { Saves.mobileData(context) }
    AsyncFunction("setMobileData") { on: Boolean -> Saves.setMobileData(context, on) }
  }
}
