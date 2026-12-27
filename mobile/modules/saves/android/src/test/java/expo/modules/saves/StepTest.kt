package expo.modules.saves

import org.junit.Assert.assertEquals
import org.junit.Test

class StepTest {
  @Test fun partsComeOneAfterAnother() {
    assertEquals(Step(QUEUED, 1, 0), step(3, 0, 4, Ended.OK))
    assertEquals(Step(QUEUED, 2, 0), step(3, 1, 0, Ended.OK))
    assertEquals(Step(DONE, 3, 0), step(3, 2, 0, Ended.OK))
  }

  @Test fun theFileItselfIsOneDownload() = assertEquals(Step(DONE, 1, 0), step(0, 0, 0, Ended.OK))

  @Test fun aBrokenPartIsAskedForAgainAndNotForever() {
    assertEquals(Step(QUEUED, 1, 1), step(3, 1, 0, Ended.OTHER))
    assertEquals(Step(QUEUED, 1, 3), step(3, 1, 2, Ended.HTTP, 503))
    assertEquals(Step(FAILED, 1, 0, "network"), step(3, 1, MAX_TRIES - 1, Ended.OTHER))
  }

  @Test fun whatNoTryMendsIsSaid() {
    assertEquals(Step(EXPIRED, 1, 0), step(3, 1, 0, Ended.HTTP, 403))
    assertEquals(Step(FAILED, 1, 0, "gone"), step(3, 1, 0, Ended.HTTP, 404))
    assertEquals(Step(FAILED, 1, 0, "space"), step(3, 1, 0, Ended.SPACE))
    assertEquals(Step(FAILED, 1, 0, "stopped"), step(3, 1, 0, Ended.GONE))
  }
}
