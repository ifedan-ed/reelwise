package expo.modules.mpvplayer

import org.junit.Assert.assertEquals
import org.junit.Test

class SurfaceLoadsTest {
  private val gate = SurfaceLoads()
  private val opened = mutableListOf<String>()

  @Test fun loadBeforeTheSurfaceWaitsForItsFirstUsableSize() {
    gate.load { opened.add("first") }
    gate.sized(960, 540) // A callback after the previous surface went away.
    gate.attached()
    gate.sized(0, 0)
    assertEquals(emptyList<String>(), opened)
    gate.sized(960, 540)
    gate.sized(540, 960)
    assertEquals(listOf("first"), opened)
  }

  @Test fun readyStartsImmediatelyAndReattachmentDoesNotRestartPlayback() {
    gate.attached()
    gate.sized(960, 540)
    gate.load { opened.add("first") }
    assertEquals(listOf("first"), opened)
    gate.detached()
    gate.attached()
    gate.sized(960, 540)
    assertEquals(listOf("first"), opened)
  }

  @Test fun theNewestRequestReplacesOneWaitingForReattachment() {
    gate.attached()
    gate.sized(960, 540)
    gate.detached()
    gate.load { opened.add("old") }
    gate.load { opened.add("new") }
    gate.attached()
    assertEquals(emptyList<String>(), opened)
    gate.sized(960, 540)
    assertEquals(listOf("new"), opened)
  }

  @Test fun stopAndReleaseDiscardThePendingRequest() {
    gate.load { opened.add("stopped") }
    gate.cancel()
    gate.attached()
    gate.sized(960, 540)
    gate.detached()
    gate.load { opened.add("closed") }
    gate.release()
    gate.attached()
    gate.sized(960, 540)
    gate.load { opened.add("late") }
    assertEquals(emptyList<String>(), opened)
  }

  @Test fun aLoadMayReplaceItselfWithoutBeingStartedTwice() {
    gate.load {
      opened.add("first")
      gate.load { opened.add("replacement") }
    }
    gate.attached()
    gate.sized(960, 540)
    gate.sized(960, 540)
    assertEquals(listOf("first", "replacement"), opened)
  }
}
