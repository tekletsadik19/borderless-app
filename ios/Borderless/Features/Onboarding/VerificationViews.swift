import BorderlessNetworking
import BorderlessUI
import SwiftUI
import UIKit

/// Identity verification: intro, choose a document, photograph it, take a
/// selfie, wait for the decision. Every step but the decision can be left
/// with "Not now"; an unverified account can look around but not send.
struct KycIntroView: View {
    let model: OnboardingViewModel

    var body: some View {
        ScreenScaffold(title: "Verify your identity", subtitle: "It takes about 2 minutes. You'll need your passport or ID card. We must confirm who you are before you can send money.") {
            VStack(alignment: .leading, spacing: BSpacing.md) {
                bullet("person.text.rectangle", "A photo of your ID")
                bullet("faceid", "A quick selfie")
                bullet("lock.shield", "Your photos are encrypted and only used to verify you")
            }
            .padding(.top, BSpacing.sm)
        } footer: {
            VStack(spacing: BSpacing.xs) {
                PrimaryButton("Verify now") { model.send(.verifyNow) }
                PrimaryButton("Not now", style: .secondary) { model.send(.skipVerification) }
            }
        }
    }

    private func bullet(_ symbol: String, _ text: LocalizedStringKey) -> some View {
        HStack(spacing: BSpacing.sm) {
            Circle().fill(BColor.surface).frame(width: BSize.avatar, height: BSize.avatar)
                .overlay(Image(systemName: symbol).font(.system(size: 18, weight: .medium)).foregroundStyle(BColor.ink))
            Text(text).bFont(.body).foregroundStyle(BColor.textPrimary).fixedSize(horizontal: false, vertical: true)
            Spacer()
        }
        .accessibilityElement(children: .combine)
    }
}

struct KycDocumentTypeView: View {
    let model: OnboardingViewModel

    private func symbol(_ type: KycDocumentType) -> String {
        switch type {
        case .passport: "person.text.rectangle"
        case .idCard: "creditcard"
        case .residencePermit: "doc.text"
        }
    }

    private func title(_ type: KycDocumentType) -> LocalizedStringKey {
        switch type {
        case .passport: "Passport"
        case .idCard: "ID card"
        case .residencePermit: "Residence permit"
        }
    }

    var body: some View {
        let state = model.state
        ScreenScaffold(title: "Choose your document", subtitle: "It must be valid and issued in your name.") {
            VStack(spacing: 0) {
                ForEach(KycDocumentType.allCases) { type in
                    Button { model.send(.documentSelected(type)) } label: {
                        HStack(spacing: BSpacing.sm) {
                            Circle().fill(BColor.surface).frame(width: BSize.avatar, height: BSize.avatar)
                                .overlay(Image(systemName: symbol(type)).font(.system(size: 18, weight: .medium)).foregroundStyle(BColor.ink))
                            Text(title(type)).bFont(.headline).foregroundStyle(BColor.textPrimary)
                            Spacer()
                            Image(systemName: "chevron.forward").font(.system(size: 14, weight: .semibold)).foregroundStyle(BColor.textSecondary)
                        }
                        .frame(minHeight: BSize.row)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    Divider().overlay(BColor.separator)
                }
                FailureBanner(failure: state.failure).padding(.top, BSpacing.sm)
            }
            .overlay { if state.isLoading { ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity).background(BColor.background.opacity(0.6)) } }
        }
    }
}

/// Photograph the document, or take the selfie: same layout, different frame.
struct KycCaptureView: View {
    let model: OnboardingViewModel
    let isSelfie: Bool
    @State private var showsCamera = false

    var body: some View {
        let state = model.state
        ScreenScaffold(
            title: isSelfie ? "Take a selfie" : "Photograph your document",
            subtitle: isSelfie
                ? "Look straight at the camera in good light. Take off glasses and hats."
                : "Place it inside the frame. All four corners and the text must be clear."
        ) {
            VStack(spacing: BSpacing.md) {
                frame
                SendFailureText(failure: state.failure)
            }
            .padding(.top, BSpacing.md)
        } footer: {
            PrimaryButton("Take photo", systemImage: "camera.fill", isLoading: state.isLoading) { capture() }
        }
        .fullScreenCover(isPresented: $showsCamera) {
            CameraPicker(front: isSelfie) { data in
                showsCamera = false
                if let data { model.send(.photoCaptured(data)) }
            }
            .ignoresSafeArea()
        }
    }

    private var frame: some View {
        Group {
            if isSelfie {
                Circle().strokeBorder(BColor.ink, style: StrokeStyle(lineWidth: 3, dash: [10, 8]))
                    .frame(width: 240, height: 240)
                    .overlay(Image(systemName: "person.fill").font(.system(size: 88)).foregroundStyle(BColor.separator))
            } else {
                RoundedRectangle(cornerRadius: BRadius.md).strokeBorder(BColor.ink, style: StrokeStyle(lineWidth: 3, dash: [10, 8]))
                    .aspectRatio(1.58, contentMode: .fit)
                    .overlay(Image(systemName: "person.text.rectangle").font(.system(size: 64)).foregroundStyle(BColor.separator))
            }
        }
        .frame(maxWidth: .infinity)
        .accessibilityHidden(true)
    }

    private func capture() {
        if CameraPicker.isAvailable(front: isSelfie) {
            showsCamera = true
        } else {
            // No camera (Simulator): a tiny placeholder image keeps the flow testable.
            model.send(.photoCaptured(SimulatedPhoto.jpeg))
        }
    }
}

struct SendFailureText: View {
    let failure: OnboardingState.Failure?

    var body: some View { FailureBanner(failure: failure) }
}

enum SimulatedPhoto {
    static let jpeg: Data = {
        let size = CGSize(width: 8, height: 8)
        return UIGraphicsImageRenderer(size: size).jpegData(withCompressionQuality: 0.5) { context in
            UIColor.gray.setFill()
            context.fill(CGRect(origin: .zero, size: size))
        }
    }()
}

/// The system camera. Photos are compressed here so uploads stay small.
struct CameraPicker: UIViewControllerRepresentable {
    let front: Bool
    let onFinish: (Data?) -> Void

    static func isAvailable(front: Bool) -> Bool {
        UIImagePickerController.isSourceTypeAvailable(.camera)
            && UIImagePickerController.isCameraDeviceAvailable(front ? .front : .rear)
    }

    func makeUIViewController(context: Context) -> UIImagePickerController {
        let picker = UIImagePickerController()
        picker.sourceType = .camera
        picker.cameraDevice = front ? .front : .rear
        picker.delegate = context.coordinator
        return picker
    }

    func updateUIViewController(_ picker: UIImagePickerController, context: Context) {}
    func makeCoordinator() -> Coordinator { Coordinator(onFinish: onFinish) }

    final class Coordinator: NSObject, UIImagePickerControllerDelegate, UINavigationControllerDelegate {
        let onFinish: (Data?) -> Void
        init(onFinish: @escaping (Data?) -> Void) { self.onFinish = onFinish }

        func imagePickerController(_ picker: UIImagePickerController, didFinishPickingMediaWithInfo info: [UIImagePickerController.InfoKey: Any]) {
            onFinish((info[.originalImage] as? UIImage)?.jpegData(compressionQuality: 0.7))
        }

        func imagePickerControllerDidCancel(_ picker: UIImagePickerController) { onFinish(nil) }
    }
}

struct KycCheckingView: View {
    var body: some View {
        VStack(spacing: BSpacing.md) {
            Spacer()
            ProgressView().controlSize(.large)
            Text("Checking your details").bFont(.title).foregroundStyle(BColor.textPrimary)
            Text("This usually takes less than a minute.").bFont(.body).foregroundStyle(BColor.textSecondary)
            Spacer()
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
        .padding(.horizontal, ScreenScaffold<EmptyView, EmptyView>.horizontalMargin)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.updatesFrequently)
    }
}

struct KycResultView: View {
    let model: OnboardingViewModel

    var body: some View {
        let state = model.state
        let outcome = state.kycOutcome
        let (symbol, color): (String, Color) = switch outcome {
        case .approved: ("checkmark", BColor.accent)
        case .needsReview: ("clock.fill", BColor.ink)
        case .rejected, nil: ("exclamationmark", BColor.danger)
        }
        ScreenScaffold(title: nil) {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                Circle().fill(color.opacity(0.12)).frame(width: 72, height: 72)
                    .overlay(Image(systemName: symbol).font(.system(size: 28, weight: .bold)).foregroundStyle(color))
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: BSpacing.xs) {
                    Text(title(outcome)).bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
                    Text(detail(outcome)).bFont(.body).foregroundStyle(BColor.textSecondary)
                }
                .fixedSize(horizontal: false, vertical: true)
            }
            .padding(.top, BSpacing.lg)
        } footer: {
            switch outcome {
            case .approved, .needsReview:
                PrimaryButton("Continue") { model.send(.continueAfterVerification) }
            case .rejected, nil:
                VStack(spacing: BSpacing.xs) {
                    PrimaryButton("Try again") { model.send(.retryVerification) }
                    PrimaryButton("Not now", style: .secondary) { model.send(.skipVerification) }
                }
            }
        }
    }

    private func title(_ outcome: KycOutcome?) -> LocalizedStringKey {
        switch outcome {
        case .approved: "You're verified"
        case .needsReview: "We're reviewing your documents"
        case .rejected: "We couldn't verify you"
        case nil: "Something went wrong"
        }
    }

    private func detail(_ outcome: KycOutcome?) -> LocalizedStringKey {
        switch outcome {
        case .approved: "You can now send money with full limits."
        case .needsReview: "This usually takes up to a day. We'll notify you as soon as it's done."
        case .rejected: "The photos weren't clear enough. Try again in a well-lit place."
        case nil: "Check your connection and try again."
        }
    }
}
