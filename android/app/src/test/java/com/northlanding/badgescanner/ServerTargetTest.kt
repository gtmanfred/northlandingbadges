package com.northlanding.badgescanner

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ServerTargetTest {
    private val production = "https://northlandingbadges.fly.dev/"

    @Test
    fun productionUsesTheBuildConfigUrlWithoutATrailingSlash() {
        assertEquals("https://northlandingbadges.fly.dev", ServerTarget.Production.baseUrl(production))
    }

    @Test
    fun aReviewAppUsesTheConventionalHostForItsPullRequest() {
        assertEquals(
            "https://northlandingbadges-pr-123.fly.dev",
            ServerTarget.ReviewApp(123).baseUrl(production),
        )
    }

    @Test
    fun onlyPlainPullRequestNumbersAreAccepted() {
        assertEquals(123, parsePullRequestNumber("123"))
        assertEquals(7, parsePullRequestNumber("  7 "))
        assertEquals(12, parsePullRequestNumber("012"))
        for (bad in listOf("", " ", "0", "-5", "1.5", "12a", "pr-12", "1234567", "12/evil.example.com", "12@evil.example.com")) {
            assertNull("accepted \"$bad\"", parsePullRequestNumber(bad))
        }
    }

    @Test
    fun theLabelIsOnlyShownWhenNotOnProduction() {
        assertNull(ServerTarget.Production.label())
        assertEquals("PR 123", ServerTarget.ReviewApp(123).label())
    }

    @Test
    fun aTargetSurvivesBeingStoredAndLoaded() {
        assertEquals(ServerTarget.Production, parseServerTarget(ServerTarget.Production.serialize()))
        assertEquals(ServerTarget.ReviewApp(42), parseServerTarget(ServerTarget.ReviewApp(42).serialize()))
    }

    @Test
    fun anythingUnreadableFallsBackToProduction() {
        for (stored in listOf(null, "", "garbage", "pr:", "pr:abc", "pr:0", "pr:12/x")) {
            assertEquals("for $stored", ServerTarget.Production, parseServerTarget(stored))
        }
    }
}
