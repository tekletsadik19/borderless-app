import BorderlessUI
import SwiftUI

/// Help center: topics -> articles -> article. Three taps at most.
struct HelpCenterView: View {
    @Environment(\.locale) private var locale
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var chatHandoff: HelpChatHandoff?

    private var language: String { locale.language.languageCode?.identifier ?? "en" }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: BSpacing.md) {
                    if query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                        topics
                    } else {
                        results
                    }
                }
                .padding(.horizontal, BSpacing.lg)
                .padding(.bottom, BSpacing.xl)
            }
            .background(BColor.background)
            .navigationTitle(Text("Help center"))
            .navigationBarTitleDisplayMode(.large)
            .searchable(text: $query, prompt: Text("Search help"))
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button { dismiss() } label: {
                        Ph(.x, .bold, size: 16)
                            .foregroundStyle(BColor.textPrimary)
                            .frame(width: BSize.button, height: BSize.button)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text("Close"))
                }
            }
            .navigationDestination(for: HelpTopic.self) { HelpTopicView(topic: $0, language: language) }
            .navigationDestination(for: HelpArticle.self) { article in
                HelpArticleView(article: article, language: language) { handoff in
                    chatHandoff = handoff
                }
            }
        }
        .sheet(item: $chatHandoff) { handoff in
            HelpSupportChatView(handoff: handoff)
                .presentationDetents([.medium, .large])
                .presentationDragIndicator(.visible)
        }
    }

    private var topics: some View {
        VStack(spacing: 0) {
            ForEach(HelpTopic.allCases) { topic in
                NavigationLink(value: topic) {
                    HelpRow(title: topic.title.resolved(for: language), detail: nil)
                }
                .buttonStyle(.plain)
                if topic != HelpTopic.allCases.last { Rectangle().fill(BColor.separator).frame(height: 1) }
            }
        }
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
    }

    @ViewBuilder private var results: some View {
        let found = HelpSearch.search(query, language: language)
        if found.isEmpty {
            Text("No articles match your search.").bFont(.body).foregroundStyle(BColor.textSecondary)
        } else {
            HelpArticleList(articles: found, language: language)
        }
    }
}

struct HelpRow: View {
    let title: String
    let detail: String?

    var body: some View {
        HStack(spacing: BSpacing.sm) {
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text(verbatim: title).bFont(.headline).foregroundStyle(BColor.textPrimary).multilineTextAlignment(.leading)
                if let detail { Text(verbatim: detail).bFont(.callout).foregroundStyle(BColor.textSecondary).multilineTextAlignment(.leading) }
            }
            Spacer(minLength: BSpacing.xs)
            Ph(.caretRight, .regular, size: 16).foregroundStyle(BColor.textSecondary).accessibilityHidden(true)
        }
        .padding(BSpacing.sm)
        .frame(minHeight: 44)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}

struct HelpArticleList: View {
    let articles: [HelpArticle]
    let language: String

    var body: some View {
        VStack(spacing: 0) {
            ForEach(articles) { article in
                NavigationLink(value: article) {
                    HelpRow(title: article.title.resolved(for: language), detail: article.summary.resolved(for: language))
                }
                .buttonStyle(.plain)
                if article != articles.last { Rectangle().fill(BColor.separator).frame(height: 1) }
            }
        }
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
    }
}

struct HelpTopicView: View {
    let topic: HelpTopic
    let language: String

    var body: some View {
        ScrollView {
            HelpArticleList(articles: HelpLibrary.articles(in: topic), language: language)
                .padding(.horizontal, BSpacing.lg)
        }
        .background(BColor.background)
        .navigationTitle(Text(verbatim: topic.title.resolved(for: language)))
        .navigationBarTitleDisplayMode(.large)
    }
}

struct HelpArticleView: View {
    let article: HelpArticle
    let language: String
    private let onTalkToPerson: (HelpChatHandoff) -> Void
    @State private var helpful: Bool?

    init(
        article: HelpArticle,
        language: String,
        onTalkToPerson: @escaping (HelpChatHandoff) -> Void = { _ in }
    ) {
        self.article = article
        self.language = language
        self.onTalkToPerson = onTalkToPerson
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.md) {
                Text(verbatim: article.title.resolved(for: language)).bFont(.title).foregroundStyle(BColor.textPrimary)
                    .accessibilityAddTraits(.isHeader)
                Text(verbatim: article.body.resolved(for: language)).bFont(.body).foregroundStyle(BColor.textPrimary)
                    .fixedSize(horizontal: false, vertical: true)
                footer
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, BSpacing.lg)
            .padding(.bottom, BSpacing.xl)
        }
        .background(BColor.background)
        .navigationBarTitleDisplayMode(.inline)
    }

    private var footer: some View {
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            if let helpful {
                Group {
                    if helpful { Text("Thanks for your feedback.") } else { Text("Thanks. We will keep improving this article.") }
                }
                .bFont(.callout).foregroundStyle(BColor.textSecondary)
            } else {
                Text("Was this helpful?").bFont(.headline).foregroundStyle(BColor.textPrimary)
                HStack(spacing: BSpacing.sm) {
                    PrimaryButton("Yes", style: .secondary) { helpful = true }
                    PrimaryButton("No", style: .secondary) { helpful = false }
                }
            }
            Text("Still need help?").bFont(.headline).foregroundStyle(BColor.textPrimary).padding(.top, BSpacing.xs)
            PrimaryButton("Talk to a person", style: .primary, icon: .users) {
                onTalkToPerson(HelpChatHandoff(article: article, language: language))
            }
            .accessibilityHint(Text("Starts a support chat with this article attached."))
        }
        .padding(BSpacing.md)
        .frame(maxWidth: .infinity, alignment: .leading)
        .cardStyle()
    }
}

/// The offline support handoff. It makes the article attachment visible now;
/// an eventual support client can submit `HelpChatHandoff` without changing
/// the Help center's navigation or bundled content.
struct HelpSupportChatView: View {
    let handoff: HelpChatHandoff
    @Environment(\.dismiss) private var dismiss
    @State private var message = ""
    @State private var started = false

    var body: some View {
        NavigationStack {
            ScreenScaffold(
                title: "Talk to a person",
                subtitle: "We'll attach the help article you were reading."
            ) {
                ScrollView {
                    VStack(alignment: .leading, spacing: BSpacing.md) {
                        if started { startedNotice }
                        attachment
                        messageField
                    }
                    .padding(.vertical, BSpacing.xs)
                }
                .scrollIndicators(.hidden)
            } footer: {
                PrimaryButton("Start chat", icon: .paperPlaneTilt) { started = true }
                    .disabled(started)
                    .accessibilityHint(Text("Starts a support chat and includes the attached help article."))
            }
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button { dismiss() } label: {
                        Ph(.x, .bold, size: 16)
                            .foregroundStyle(BColor.textPrimary)
                            .frame(width: BSize.button, height: BSize.button)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text("Close"))
                }
            }
            .navigationBarTitleDisplayMode(.inline)
        }
    }

    private var attachment: some View {
        HStack(alignment: .top, spacing: BSpacing.sm) {
            Ph(.fileText, .regular, size: 22)
                .foregroundStyle(BColor.accent)
                .frame(width: BSize.avatar, height: BSize.avatar)
                .background(BColor.background, in: Circle())
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text("Help article attached").bFont(.caption).fontWeight(.semibold).foregroundStyle(BColor.textSecondary)
                Text(verbatim: handoff.article.title).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 0)
        }
        .padding(BSpacing.md)
        .frame(maxWidth: .infinity, alignment: .leading)
        .cardStyle()
        .accessibilityElement(children: .combine)
    }

    private var messageField: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("What do you need help with?").bFont(.headline).foregroundStyle(BColor.textPrimary)
            TextField("Add a message (optional)", text: $message, axis: .vertical)
                .bFont(.body)
                .foregroundStyle(BColor.textPrimary)
                .lineLimit(2...5)
                .padding(BSpacing.sm)
                .frame(minHeight: BSize.field, alignment: .topLeading)
                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                .accessibilityHint(Text("Your message will be sent with the attached article."))
        }
    }

    private var startedNotice: some View {
        HStack(alignment: .top, spacing: BSpacing.sm) {
            Ph(.checkCircle, .fill, size: 22).foregroundStyle(BColor.success)
            Group {
                if message.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    Text("Your support chat is ready. The article is attached to the conversation.")
                } else {
                    Text("Your message and the article are attached to the support conversation.")
                }
            }
                .bFont(.callout)
                .foregroundStyle(BColor.textSecondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(BSpacing.md)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(BColor.success.opacity(0.12), in: RoundedRectangle(cornerRadius: BRadius.md))
        .accessibilityElement(children: .combine)
    }
}
