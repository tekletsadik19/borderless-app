import Foundation

/// Pure, offline search over the bundled articles. Title matches outrank
/// summary matches, which outrank body matches. All words must match
/// somewhere (case and diacritic insensitive).
enum HelpSearch {
    static func search(_ query: String, in articles: [HelpArticle] = HelpLibrary.articles, language: String = "en") -> [HelpArticle] {
        let words = query
            .split(whereSeparator: \.isWhitespace)
            .map { fold(String($0), language: language) }
            .filter { !$0.isEmpty }
        guard !words.isEmpty else { return [] }
        var scored: [(HelpArticle, Int, Int)] = []
        for (index, article) in articles.enumerated() {
            let title = fold(article.title.resolved(for: language), language: language)
            let summary = fold(article.summary.resolved(for: language), language: language)
            let body = fold(article.body.resolved(for: language), language: language)
            var score = 0
            var matchedAll = true
            for word in words {
                if title.contains(word) { score += 10 }
                else if summary.contains(word) { score += 4 }
                else if body.contains(word) { score += 1 }
                else { matchedAll = false; break }
            }
            if matchedAll { scored.append((article, score, index)) }
        }
        return scored.sorted { $0.1 != $1.1 ? $0.1 > $1.1 : $0.2 < $1.2 }.map(\.0)
    }

    private static func fold(_ text: String, language: String) -> String {
        text.folding(
            options: [.caseInsensitive, .diacriticInsensitive, .widthInsensitive],
            locale: Locale(identifier: language)
        )
    }
}
