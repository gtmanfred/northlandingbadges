package com.northlanding.badgescanner

private const val REVIEW_HOST_PREFIX = "northlandingbadges-pr-"
private const val MAX_PR_DIGITS = 6

/**
 * Which badge service the app talks to. Developer mode can switch from production
 * to a pull request's review app. Only a PR number is ever accepted, never a host,
 * so the app cannot be pointed anywhere else.
 */
sealed interface ServerTarget {
    data object Production : ServerTarget
    data class ReviewApp(val pullRequest: Int) : ServerTarget
}

/** A positive PR number written with digits only, or null. */
fun parsePullRequestNumber(raw: String): Int? {
    val text = raw.trim()
    if (text.isEmpty() || text.length > MAX_PR_DIGITS || !text.all { it in '0'..'9' }) return null
    return text.toInt().takeIf { it >= 1 }
}

fun ServerTarget.baseUrl(productionUrl: String): String = when (this) {
    ServerTarget.Production -> productionUrl.trimEnd('/')
    is ServerTarget.ReviewApp -> "https://$REVIEW_HOST_PREFIX$pullRequest.fly.dev"
}

/** Text for the always-visible banner, or null on production. */
fun ServerTarget.label(): String? = when (this) {
    ServerTarget.Production -> null
    is ServerTarget.ReviewApp -> "PR $pullRequest"
}

fun ServerTarget.serialize(): String = when (this) {
    ServerTarget.Production -> "production"
    is ServerTarget.ReviewApp -> "pr:$pullRequest"
}

/** Anything unreadable means production, the safe default at the gate. */
fun parseServerTarget(stored: String?): ServerTarget {
    val number = stored?.takeIf { it.startsWith("pr:") }?.removePrefix("pr:")?.let(::parsePullRequestNumber)
    return if (number != null) ServerTarget.ReviewApp(number) else ServerTarget.Production
}
