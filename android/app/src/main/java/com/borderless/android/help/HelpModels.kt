package com.borderless.android.help

import java.text.Normalizer
import java.util.Locale

/** Per-language text. English is required; others fall back to it when missing (iOS `HelpText`). */
data class HelpText(val en: String, val am: String? = null, val om: String? = null, val ti: String? = null) {
    fun resolved(code: String): String {
        val base = code.split('-', '_').firstOrNull().orEmpty()
        val value = when (base) { "am" -> am; "om" -> om; "ti" -> ti; else -> en }
        return value?.takeIf { it.isNotBlank() } ?: en
    }
}

enum class HelpTopic { Sending, Fees, Holds, Security, Wallet }

data class HelpArticle(val id: String, val topic: HelpTopic, val title: HelpText, val summary: HelpText, val body: HelpText)

object HelpLibrary {
    val articles get() = HelpLibraryData.articles
    fun articles(topic: HelpTopic) = articles.filter { it.topic == topic }
    fun title(topic: HelpTopic) = HelpLibraryData.topicTitles.getValue(topic)
}

/**
 * Offline search over the bundled articles. Title matches outrank summary matches, which outrank body matches.
 * Every word must match somewhere, ignoring case and diacritics (iOS `HelpSearch`).
 */
object HelpSearch {
    fun search(query: String, language: String = "en", articles: List<HelpArticle> = HelpLibrary.articles): List<HelpArticle> {
        val words = query.split(Regex("\\s+")).map(::fold).filter { it.isNotEmpty() }
        if (words.isEmpty()) return emptyList()
        return articles.withIndex().mapNotNull { (index, a) ->
            val title = fold(a.title.resolved(language)); val summary = fold(a.summary.resolved(language)); val body = fold(a.body.resolved(language))
            var score = 0
            for (w in words) {
                score += when { w in title -> 10; w in summary -> 4; w in body -> 1; else -> return@mapNotNull null }
            }
            Triple(a, score, index)
        }.sortedWith(compareByDescending<Triple<HelpArticle, Int, Int>> { it.second }.thenBy { it.third }).map { it.first }
    }

    private fun fold(text: String): String =
        Normalizer.normalize(text.trim().lowercase(Locale.ROOT), Normalizer.Form.NFD).replace(Regex("\\p{Mn}+"), "")
}
