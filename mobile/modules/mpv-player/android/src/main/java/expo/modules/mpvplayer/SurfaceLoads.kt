package expo.modules.mpvplayer

/**
 * All calls are on the view thread. Opening a stream before the Android
 * surface is ready makes mpv drop its video track and continue with audio.
 * Retain only the newest load until a valid surface has a usable size.
 */
internal class SurfaceLoads {
  private var attached = false
  private var ready = false
  private var released = false
  private var pending: (() -> Unit)? = null

  fun load(open: () -> Unit) {
    if (released) return
    if (ready) open() else pending = open
  }

  fun attached() {
    attached = !released
    ready = false
  }

  fun sized(width: Int, height: Int) {
    ready = attached && width > 0 && height > 0
    if (!ready) return
    val open = pending ?: return
    pending = null
    open()
  }

  fun detached() {
    attached = false
    ready = false
  }

  fun cancel() { pending = null }

  fun release() {
    released = true
    cancel()
    detached()
  }
}
