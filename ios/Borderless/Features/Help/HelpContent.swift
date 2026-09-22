import Foundation

/// Per-language text. English is required; am/om/ti stay nil until the
/// reviewed translations land (#33) and then fall back to English.
struct HelpText: Equatable, Hashable {
    var en: String
    var am: String?
    var om: String?
    var ti: String?

    init(_ en: String, am: String? = nil, om: String? = nil, ti: String? = nil) {
        self.en = en; self.am = am; self.om = om; self.ti = ti
    }

    /// `code` is a BCP 47 language code such as "am" or "am-ET".
    func resolved(for code: String) -> String {
        let base = code.split(whereSeparator: { $0 == "-" || $0 == "_" }).first.map(String.init) ?? "en"
        let value: String? = switch base {
        case "am": am
        case "om": om
        case "ti": ti
        default: en
        }
        guard let value, !value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return en }
        return value
    }
}

enum HelpTopic: String, CaseIterable, Identifiable, Hashable {
    case sending, fees, holds, security, wallet
    var id: String { rawValue }

    var title: HelpText {
        switch self {
        case .sending: HelpText("Sending money", am: "ገንዘብ መላክ", om: "Maallaqa erguu", ti: "ገንዘብ ምልኣኽ")
        case .fees: HelpText("Fees and rates", am: "ክፍያዎች እና ተመኖች", om: "Kaffaltii fi gatii", ti: "ክፍሊታትን ተመንን")
        case .holds: HelpText("Holds and reviews", am: "ማቆየት እና ግምገማዎች", om: "Qabuu fi gamaaggama", ti: "ምቛም ከምኡ'ውን ግምገማታት")
        case .security: HelpText("Security and scams", am: "ደህንነት እና ማጭበርበሮች", om: "Nageenya fi gowwoomsaa", ti: "ድሕንነትን ምትላልን")
        case .wallet: HelpText("Wallet and adding money", am: "ቦርሳ እና ገንዘብ ማስገባት", om: "Warqii fi maallaqa dabaluu", ti: "ዋሌት ከምኡ'ውን ገንዘብ ምውሳኽ")
        }
    }
}

struct HelpArticle: Identifiable, Equatable, Hashable {
    let id: String
    let topic: HelpTopic
    let title: HelpText
    let summary: HelpText
    let body: HelpText
}

/// The exact bundled article a customer was reading when they ask for help.
/// Keeping both its stable ID and the resolved text lets a future chat client
/// render a useful attachment without having to guess the user's language.
struct HelpArticleAttachment: Identifiable, Equatable {
    let id: String
    let title: String
    let body: String

    init(article: HelpArticle, language: String) {
        id = article.id
        title = article.title.resolved(for: language)
        body = article.body.resolved(for: language)
    }
}

/// The local handoff contract for support. It deliberately has no network
/// dependency: the Help center stays usable offline, and a future chat client
/// can send this value unchanged when that service is wired in.
struct HelpChatHandoff: Identifiable, Equatable {
    let article: HelpArticleAttachment

    var id: String { article.id }

    init(article: HelpArticle, language: String) {
        self.article = HelpArticleAttachment(article: article, language: language)
    }
}

enum HelpLibrary {
    static let articles: [HelpArticle] = [
        HelpArticle(
            id: "send-first-transfer", topic: .sending,
            title: HelpText("How to send money", am: "ገንዘብ እንዴት መላክ ይቻላል", om: "Maallaqa akkamiin ergamu", ti: "ገንዘብ ብኸመይ ይልኣኽ"),
            summary: HelpText("Amount, recipient, review, done.", am: "መጠን፣ ተቀባይ፣ ገምግም፣ ተከናውኗል።", om: "Hamma, fudhataa, gamaaggama, xumura.", ti: "መጠን፣ ተቐባሊ፣ ገምግም፣ ተፈጺሙ።"),
            body: HelpText("""
            Tap Send, enter how much you want to send, and choose who receives it. You see exactly what they will get before you commit.

            Check the recipient name and the delivery option on the review screen. When you confirm, we lock the rate and start the transfer. You can follow every step in Activity.

            Your first transfer may ask you to finish identity verification. It only takes a few minutes and you only do it once.
            """)),
        HelpArticle(
            id: "send-track", topic: .sending,
            title: HelpText("Tracking a transfer", am: "ዝውውርን መከታተል", om: "Dabarsa hordofuu", ti: "ምስግጋር ምክትታል"),
            summary: HelpText("What each status means.", am: "እያንዳንዱ ሁኔታ ምን ማለት ነው።", om: "Haalli tokkoon tokkoo maal jechuu?", ti: "ነፍሲ ወከፍ ኩነታት እንታይ ማለት'ዩ።"),
            body: HelpText("""
            Open Activity and tap a transfer to see its tracker. The steps are: received, being checked, on its way, and delivered.

            Most transfers move through these steps within minutes. Delivery to a bank or mobile wallet depends on the receiving provider, and some pay out only during business hours.

            You get a notification when the money is delivered. If a step takes longer than expected, the tracker tells you why.
            """)),
        HelpArticle(
            id: "send-cancel-refund", topic: .sending,
            title: HelpText("Cancelling a transfer and getting a refund", am: "ዝውውር መሰረዝ እና ገንዘብ ማስመለስ", om: "Dabarsa haquu fi deebii argachuu", ti: "ምስግጋር ምስራዝን ገንዘብ ምምላስን"),
            summary: HelpText("When you can cancel and when the money returns.", am: "መቼ ማቋረጥ እንደሚችሉ እና ገንዘቡ መቼ እንደሚመለስ።", om: "Yoom haquu dandeessu fi maallaqni yoom deebi'u.", ti: "መዓስ ከተቛርጹ ከምኡ'ውን ገንዘብ መዓስ ይምለስ።"),
            body: HelpText("""
            You can cancel a transfer from its tracker until it is on its way to the recipient. After that, the money has left and cancelling is no longer possible.

            When a transfer is cancelled or cannot be completed, the full amount, including the fee, goes back to your Borderless wallet or original payment method. Wallet refunds are usually immediate. Card and bank refunds can take a few business days to show, depending on your bank.

            If the recipient details were wrong and the money was already delivered, contact support and we will help you try to recover it.
            """)),
        HelpArticle(
            id: "fees-quote", topic: .fees,
            title: HelpText("Understanding your quote", am: "ግምትዎን መረዳት", om: "Tilmaama kee hubachuu", ti: "ግምትኻ ምርዳእ"),
            summary: HelpText("The fee, the rate and what arrives are shown up front.", am: "ክፍያው፣ ተመኑ እና የሚደርሰው ቀድመው ይታያሉ።", om: "Kaffaltii, gatii fi kan ga'u duraan agarsiifama.", ti: "ክፍሊት፣ ተመን ከምኡ'ውን ዝበጽሕ ቀዲሙ ይረአ።"),
            body: HelpText("""
            Before you confirm, the quote shows three things: the fee we charge, the exchange rate, and the exact amount your recipient receives.

            There are no hidden charges added later. If you see a different number on the review screen than on the amount screen, the quote was refreshed and we show you the new one before you pay.
            """)),
        HelpArticle(
            id: "fees-rate-lock", topic: .fees,
            title: HelpText("Rate lock", am: "ተመን ቁልፍ", om: "Gatii cufuu", ti: "ተመን ቁሊፍ"),
            summary: HelpText("Your rate is protected for a short time.", am: "ተመንዎ ለአጭር ጊዜ ይጠበቃል።", om: "Gatiin kee yeroo gabaabaafiif eegama.", ti: "ተመንካ ንሓጺር ግዜ ይሕሎ።"),
            body: HelpText("""
            Exchange rates move all day. When you reach the review screen, we lock your rate for a short window and show a countdown.

            Confirm inside that window and you get the locked rate, even if the market moves. If the countdown ends, we simply get you a fresh quote. Nothing is charged until you confirm.
            """)),
        HelpArticle(
            id: "fees-convert", topic: .fees,
            title: HelpText("Converting currencies", am: "ገንዘብ መቀየር", om: "Maallaqa jijjiiruu", ti: "ገንዘብ ምቕያር"),
            summary: HelpText("Swap between wallet currencies at a clear rate.", am: "በቦርሳ ገንዘቦች መካከል በግልጽ ተመን ይቀያይሩ።", om: "Maallaqa warqii gidduu gatii ifaan jijjiiri.", ti: "ናይ ዋሌት ገንዘባት ብንጹር ተመን ቀያይር።"),
            body: HelpText("""
            If you hold more than one currency in your wallet, you can convert between them. Pick the two currencies and an amount, and we show the rate and what you get.

            Conversions use the same transparent approach as sending: the rate and any fee are shown before you confirm. Converted money is available in your wallet straight away.
            """)),
        HelpArticle(
            id: "holds-why", topic: .holds,
            title: HelpText("Why a transfer can be held", am: "ዝውውር ለምን ሊቆይ ይችላል", om: "Maaliif dabarsi qabamuu danda'a", ti: "ስለምንታይ ምስግጋር ክቛም ይኽእል"),
            summary: HelpText("Safety checks that protect you and your family.", am: "እርስዎን እና ቤተሰብዎን የሚጠብቁ የደህንነት ምርመራዎች።", om: "Sakatta'iinsa nageenya si fi maatii kee eegu.", ti: "ንዓኻን ስድራኻን ዝሕልዉ ናይ ድሕንነት ምርመራታት።"),
            body: HelpText("""
            Financial rules require us to check some transfers before they are sent. A transfer may be held for a review when it is larger than usual, when it is your first transfer to a new recipient, or when we need to confirm your identity.

            A hold is not a rejection. It usually means we need a little more time or one more piece of information from you.
            """)),
        HelpArticle(
            id: "holds-expect", topic: .holds,
            title: HelpText("What to expect during a review", am: "በግምገማ ጊዜ ምን ይጠብቁ", om: "Yeroo gamaaggamaa maal eegdu", ti: "ኣብ ግዜ ግምገማ እንታይ ተጸበ"),
            summary: HelpText("Timing and what we may ask for.", am: "ጊዜ እና ምን ልንጠይቅ እንችላለን።", om: "Yeroo fi maal gaafachuu dandeenya.", ti: "ግዜን ከምኡ'ውን እንታይ ክንሓትት ንኽእል።"),
            body: HelpText("""
            Most reviews finish within a few hours. Some take up to one business day.

            We may ask you to verify your identity again or to confirm the reason for the transfer. Answer in the app and we continue straight away. You will get a notification as soon as there is a decision.

            If we cannot approve a transfer, the full amount is returned to you.
            """)),
        HelpArticle(
            id: "security-scams", topic: .security,
            title: HelpText("Staying safe from scams", am: "ከማጭበርበሮች መጠበቅ", om: "Gowwoomsaa irraa of eeguu", ti: "ካብ ምትላል ምጥንቃቕ"),
            summary: HelpText("Five checks before you send.", am: "ከመላክዎ በፊት አምስት ምርመራዎች።", om: "Osoo hin ergiin dura sakatta'iinsa shan.", ti: "ቅድሚ ምልኣኽካ ሓሙሽተ ምርመራታት።"),
            body: HelpText("""
            Borderless will never ask for your passcode or a one-time code, by message, call or email. Anyone who does is not us.

            Only send money to people you know. If someone you have not met asks for money, or an offer sounds too good to be true, stop and ask family first. Pressure to act right now is a warning sign.

            Always check the name on the account on the review screen. If it is not who you expect, do not send.
            """)),
        HelpArticle(
            id: "security-account", topic: .security,
            title: HelpText("Protecting your account", am: "መለያዎን መጠበቅ", om: "Herrega kee eeguu", ti: "ኣካውንትኻ ምሕላው"),
            summary: HelpText("Passcode, biometrics and freezing.", am: "የይለፍ ቁጥር፣ ባዮሜትሪክስ እና ማቀዝቀዝ።", om: "Jecha darbii, baayoomeetriksii fi cufuu.", ti: "ፓስኮድ፣ ባዮሜትሪክስ ከምኡ'ውን ምቕዛን።"),
            body: HelpText("""
            Choose a passcode that is not a birthday or a repeated number, and never share it. Turn on Face ID or Touch ID in Settings for faster and safer sign-in.

            If you lose your phone or think someone else has access, freeze your account from Settings. Sending and adding money pause until you unfreeze it, and your balance stays safe.
            """)),
        HelpArticle(
            id: "security-verification", topic: .security,
            title: HelpText("Verifying your identity", am: "ማንነትዎን ማረጋገጥ", om: "Eenyummaa kee mirkaneessuu", ti: "መንነትካ ምርግጋጽ"),
            summary: HelpText("Why we ask and what you need.", am: "ለምን እንጠይቃለን እና ምን ያስፈልግዎታል።", om: "Maaliif gaafanna fi maaltu si barbaachisa.", ti: "ስለምንታይ ንሓትት ከምኡ'ውን እንታይ የድልየካ።"),
            body: HelpText("""
            Licensed money services must confirm who their customers are. This keeps your money and the people you send to safe.

            You will need a valid government photo ID and a selfie. Make sure the ID is not expired, all four corners are visible, and the photo is in good light. Most people are verified within minutes. If it does not work the first time, the app tells you what to fix.
            """)),
        HelpArticle(
            id: "wallet-add-money", topic: .wallet,
            title: HelpText("Adding money to your wallet", am: "ወደ ቦርሳዎ ገንዘብ ማስገባት", om: "Gara warqii keetti maallaqa dabaluu", ti: "ናብ ዋሌትካ ገንዘብ ምውሳኽ"),
            summary: HelpText("Top up by card or bank.", am: "በካርድ ወይም ባንክ ይሙሉ።", om: "Kaardii ykn baankiitiin guuti.", ti: "ብካርድ ወይ ባንክ ምልኣዮ።"),
            body: HelpText("""
            Open Wallet and tap Add money. Choose an amount and how to pay. Card top-ups usually arrive immediately. Bank transfers can take one to two business days.

            Money in your wallet is ready to send at any time, so you can top up ahead and send with one tap when you need to.
            """)),
    ]

    static func articles(in topic: HelpTopic) -> [HelpArticle] {
        articles.filter { $0.topic == topic }
    }
}
