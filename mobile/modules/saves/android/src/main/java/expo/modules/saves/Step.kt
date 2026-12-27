package expo.modules.saves

// What happens to a copy when Android's download manager is done with one
// of its downloads. Apart from Android, so it can be tested (StepTest).

/** How a download ended. HTTP: `code` is the server's answer. */
enum class Ended { OK, HTTP, SPACE, GONE, OTHER }

/** The copy's next state; `next` and `tries` as Job's. */
data class Step(val state: String, val next: Int, val tries: Int, val reason: String = "")

/** Tries of one part before the copy is given up (Android itself has
 * already tried each a few times, waiting longer each time). */
const val MAX_TRIES = 20

/** `parts` is 0 when the copy is the file itself, one download. */
fun step(parts: Int, next: Int, tries: Int, ended: Ended, code: Int = 0): Step {
  val again = if (tries + 1 >= MAX_TRIES) Step(FAILED, next, 0, "network") else Step(QUEUED, next, tries + 1)
  return when (ended) {
    Ended.OK -> if (next + 1 >= maxOf(parts, 1)) Step(DONE, next + 1, 0) else Step(QUEUED, next + 1, 0)
    // The address ran out (six hours): the app asks for a new one.
    Ended.HTTP -> when {
      code == 401 || code == 403 -> Step(EXPIRED, next, 0)
      code == 404 || code == 410 -> Step(FAILED, next, 0, "gone")
      else -> again
    }
    Ended.SPACE -> Step(FAILED, next, 0, "space")
    // Taken off Android's list: the person stopped it in the notification.
    Ended.GONE -> Step(FAILED, next, 0, "stopped")
    Ended.OTHER -> again
  }
}

const val QUEUED = "queued"
const val RUNNING = "running"
const val EXPIRED = "expired"
const val FAILED = "failed"
const val DONE = "done"
