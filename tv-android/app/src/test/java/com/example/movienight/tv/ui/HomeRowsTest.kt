package com.example.movienight.tv.ui

import org.junit.Assert.assertEquals
import org.junit.Test

/** Where Home finds the row that has the focus as other rows load. */
class HomeRowsTest {
    @Test fun aRowIsFollowedWhenOthersLoadAboveIt() {
        assertEquals(0, rowIndex("trending:trending", listOf("trending:trending"), 0))
        // Featured and two rows came in above it.
        assertEquals(3, rowIndex("trending:trending", listOf("continue:continue", "recent:recent", "trending:trending"), 1))
    }

    @Test fun featuredIsFirstWhenThere() {
        assertEquals(0, rowIndex(FEATURED, listOf("a:a"), 1))
        assertEquals(-1, rowIndex(FEATURED, listOf("a:a"), 0))
    }

    @Test fun aRowThatIsGoneIsNowhere() {
        assertEquals(-1, rowIndex("x:x", listOf("a:a"), 1))
        assertEquals(-1, rowIndex(null, listOf("a:a"), 1))
    }
}
