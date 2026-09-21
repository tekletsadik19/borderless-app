import BorderlessNetworking
import SnapshotTesting
import SwiftUI
import XCTest
@testable import Borderless

final class HelpCenterTests: XCTestCase {
    func testNoEmptyTopics() {
        for topic in HelpTopic.allCases { XCTAssertFalse(HelpLibrary.articles(in: topic).isEmpty, "\(topic)") }
    }

    func testEveryArticleReachableFromItsTopic() {
        let reachable = HelpTopic.allCases.flatMap { HelpLibrary.articles(in: $0) }.map(\.id)
        XCTAssertEqual(Set(reachable), Set(HelpLibrary.articles.map(\.id)))
        XCTAssertEqual(reachable.count, Set(reachable).count, "ids must be unique")
        XCTAssertGreaterThanOrEqual(HelpLibrary.articles.count, 12)
    }

    func testEnglishNeverEmpty() {
        for a in HelpLibrary.articles {
            XCTAssertFalse(a.title.en.isEmpty); XCTAssertFalse(a.body.en.isEmpty); XCTAssertFalse(a.summary.en.isEmpty)
        }
    }

    func testLanguageFallback() {
        let t = HelpText("Hello", am: "ሰላም", om: "", ti: nil)
        XCTAssertEqual(t.resolved(for: "en"), "Hello")
        XCTAssertEqual(t.resolved(for: "am"), "ሰላም")
        XCTAssertEqual(t.resolved(for: "am-ET"), "ሰላም")
        XCTAssertEqual(t.resolved(for: "om"), "Hello")
        XCTAssertEqual(t.resolved(for: "ti"), "Hello")
        XCTAssertEqual(t.resolved(for: "fr"), "Hello")
    }

    func testSearchMatchesAndRanksTitleFirst() {
        let results = HelpSearch.search("rate lock")
        XCTAssertEqual(results.first?.id, "fees-rate-lock")
        let refund = HelpSearch.search("IDENTITY")
        XCTAssertEqual(refund.first?.id, "security-verification")
        XCTAssertEqual(HelpSearch.search("business hours").first?.id, "send-track", "body matches are included")
    }

    func testSearchEdgeCases() {
        XCTAssertTrue(HelpSearch.search("   ").isEmpty)
        XCTAssertTrue(HelpSearch.search("zzzzqqq").isEmpty)
        XCTAssertTrue(HelpSearch.search("scams safe").contains { $0.id == "security-scams" })
        XCTAssertTrue(HelpSearch.search("scams zzzz").isEmpty, "all words must match")
    }

    func testSearchUsesLanguageWithFallback() {
        let a = HelpArticle(id: "x", topic: .wallet, title: HelpText("Wallet", am: "ቦርሳ"), summary: HelpText("s"), body: HelpText("b"))
        XCTAssertEqual(HelpSearch.search("ቦርሳ", in: [a], language: "am").count, 1)
        XCTAssertEqual(HelpSearch.search("wallet", in: [a], language: "ti").count, 1)
    }

    func testChatHandoffAttachesTheResolvedArticle() {
        let article = HelpArticle(
            id: "article-id", topic: .security,
            title: HelpText("English title", am: "የአማርኛ ርዕስ"),
            summary: HelpText("English summary"),
            body: HelpText("English body", am: "የአማርኛ ጽሑፍ")
        )

        let amharic = HelpChatHandoff(article: article, language: "am-ET")
        XCTAssertEqual(amharic.id, "article-id")
        XCTAssertEqual(amharic.article.title, "የአማርኛ ርዕስ")
        XCTAssertEqual(amharic.article.body, "የአማርኛ ጽሑፍ")

        let fallback = HelpChatHandoff(article: article, language: "ti")
        XCTAssertEqual(fallback.article.title, "English title")
        XCTAssertEqual(fallback.article.body, "English body")
    }
}

@MainActor
final class HelpSnapshotTests: XCTestCase {
    override func invokeTest() {
        let recording = ProcessInfo.processInfo.environment["SNAPSHOT_RECORD"] == "1"
        withSnapshotTesting(record: recording ? .all : .missing) { super.invokeTest() }
    }

    private enum Screen { case topics, article, supportHandoff }

    private func snap(
        _ language: AppLanguage,
        screen: Screen,
        dynamicType: DynamicTypeSize = .large,
        testName: String = #function
    ) {
        let size = CGSize(width: 393, height: 852)
        let code = language.localeIdentifier
        let selected = HelpLibrary.articles[4]
        let content: AnyView = switch screen {
        case .topics:
            AnyView(HelpCenterView())
        case .article:
            AnyView(NavigationStack { HelpArticleView(article: selected, language: code) })
        case .supportHandoff:
            AnyView(HelpSupportChatView(handoff: HelpChatHandoff(article: selected, language: code)))
        }
        let view = content
            .environment(\.locale, Locale(identifier: code))
            .environment(\.dynamicTypeSize, dynamicType)
            .frame(width: size.width, height: size.height)
        assertSnapshot(
            of: UIHostingController(rootView: view),
            as: .image(on: .init(safeArea: .init(top: 47, left: 0, bottom: 34, right: 0), size: size, traits: .init(userInterfaceStyle: .light)), precision: 1, perceptualPrecision: 0.98),
            named: code, testName: testName
        )
    }

    func testTopicList() { AppLanguage.allCases.forEach { snap($0, screen: .topics) } }
    func testArticle() { AppLanguage.allCases.forEach { snap($0, screen: .article) } }
    func testSupportHandoff() { AppLanguage.allCases.forEach { snap($0, screen: .supportHandoff) } }
    func testArticleAtLargeText() {
        AppLanguage.allCases.forEach { snap($0, screen: .article, dynamicType: .accessibility1) }
    }
}
