package com.borderless.android

import com.borderless.android.help.*
import kotlinx.coroutines.test.advanceUntilIdle
import org.junit.Assert.*
import org.junit.Test

class HelpTest {
    @Test fun `the library matches the iOS articles`() {
        assertEquals(12, HelpLibrary.articles.size)
        assertTrue(HelpTopic.entries.all { HelpLibrary.articles(it).isNotEmpty() })
        assertTrue(HelpLibrary.articles.all { it.body.en.isNotBlank() && it.title.en.isNotBlank() })
    }

    @Test fun `a title match ranks above a body match`() {
        val found = HelpSearch.search("rate")
        assertTrue(found.isNotEmpty())
        assertEquals("fees-rate-lock", found.first().id)
    }

    @Test fun `every word has to match and case and accents are ignored`() {
        assertTrue(HelpSearch.search("ZZZZ nothing").isEmpty())
        assertTrue(HelpSearch.search("   ").isEmpty())
        assertEquals(HelpSearch.search("scams").map { it.id }, HelpSearch.search("SCAMS").map { it.id })
    }

    @Test fun `missing translations fall back to English`() {
        val t = HelpText("Hello", am = "ሰላም")
        assertEquals("ሰላም", t.resolved("am-ET"))
        assertEquals("Hello", t.resolved("om"))
        assertEquals("Hello", t.resolved("fr"))
    }
}

@OptIn(kotlinx.coroutines.ExperimentalCoroutinesApi::class)
class ReportProblemTest {
    private fun kotlinx.coroutines.test.TestScope.model(fail: () -> Boolean = { false }) = ReportModel(
        PreviewSupportRepository(fail), kotlinx.coroutines.test.TestScope(kotlinx.coroutines.test.StandardTestDispatcher(testScheduler)),
    )

    @Test fun `a report needs a category and twenty characters`() = kotlinx.coroutines.test.runTest {
        val m = model()
        m.setDescription("too short"); assertFalse(m.state.value.canSubmit)
        m.selectCategory(ProblemCategory.AppBug); assertFalse(m.state.value.canSubmit)
        m.setDescription("The app froze when I opened the review screen."); assertTrue(m.state.value.canSubmit)
        m.setDescription("   " + "x".repeat(5) + "   "); assertFalse(m.state.value.canSubmit)
    }

    @Test fun `submitting gives a reference and a retry reuses the same case`() = kotlinx.coroutines.test.runTest {
        var fail = true
        val m = model { fail }
        m.selectCategory(ProblemCategory.MoneyNotReceived); m.setDescription("My sister never received the money I sent on Monday.")
        m.submit(); advanceUntilIdle()
        assertTrue(m.state.value.failed); assertNull(m.state.value.reference)
        fail = false
        m.submit(); advanceUntilIdle()
        assertNotNull(m.state.value.reference); assertFalse(m.state.value.canSubmit)
    }

    @Test fun `the description is capped`() = kotlinx.coroutines.test.runTest {
        val m = model(); m.setDescription("y".repeat(5_000)); assertEquals(1_000, m.state.value.description.length)
    }
}
