import SwiftUI

/// Round vector flag for a region code (no emoji, so it renders the same
/// on every OS and scales cleanly). Unknown regions show their code.
public struct FlagIcon: View {
    private let regionCode: String
    private let size: CGFloat

    public init(regionCode: String, size: CGFloat = 28) {
        self.regionCode = regionCode.uppercased()
        self.size = size
    }

    public var body: some View {
        flag
            .frame(width: size, height: size)
            .clipShape(Circle())
            .overlay(Circle().strokeBorder(BColor.separator, lineWidth: 1))
            .accessibilityHidden(true)
    }

    private func hex(_ value: UInt32) -> Color {
        Color(red: Double((value >> 16) & 0xFF) / 255, green: Double((value >> 8) & 0xFF) / 255, blue: Double(value & 0xFF) / 255)
    }

    private func bands(_ colors: [Color], weights: [CGFloat]? = nil, vertical: Bool) -> some View {
        let w = weights ?? Array(repeating: 1, count: colors.count)
        let total = w.reduce(0, +)
        let layout = vertical ? AnyLayout(HStackLayout(spacing: 0)) : AnyLayout(VStackLayout(spacing: 0))
        return layout {
            ForEach(Array(colors.enumerated()), id: \.offset) { index, color in
                color.frame(
                    width: vertical ? size * w[index] / total : nil,
                    height: vertical ? nil : size * w[index] / total
                )
            }
        }
    }

    /// A cross whose vertical bar is offset toward the hoist (Nordic style).
    private func cross(_ color: Color, thickness: CGFloat, x: CGFloat = 0.36) -> some View {
        ZStack {
            color.frame(width: size * thickness, height: size).position(x: size * x, y: size / 2)
            color.frame(width: size, height: size * thickness).position(x: size / 2, y: size / 2)
        }
        .frame(width: size, height: size)
    }

    @ViewBuilder private var flag: some View {
        switch regionCode {
        case "NL": bands([hex(0xAE1C28), .white, hex(0x21468B)], vertical: false)
        case "DE": bands([.black, hex(0xDD0000), hex(0xFFCE00)], vertical: false)
        case "FR": bands([hex(0x0055A4), .white, hex(0xEF4135)], vertical: true)
        case "BE": bands([.black, hex(0xFAE042), hex(0xED2939)], vertical: true)
        case "IT": bands([hex(0x008C45), .white, hex(0xCD212A)], vertical: true)
        case "IE": bands([hex(0x169B62), .white, hex(0xFF883E)], vertical: true)
        case "AT": bands([hex(0xED2939), .white, hex(0xED2939)], vertical: false)
        case "ES": bands([hex(0xAA151B), hex(0xF1BF00), hex(0xAA151B)], weights: [1, 2, 1], vertical: false)
        case "SE": ZStack { hex(0x006AA7); cross(hex(0xFECC02), thickness: 0.2) }
        case "FI": ZStack { Color.white; cross(hex(0x003580), thickness: 0.22) }
        case "DK": ZStack { hex(0xC8102E); cross(.white, thickness: 0.14) }
        case "NO": ZStack { hex(0xBA0C2F); cross(.white, thickness: 0.24); cross(hex(0x00205B), thickness: 0.12) }
        case "CH":
            ZStack {
                hex(0xDA291C)
                Color.white.frame(width: size * 0.18, height: size * 0.56)
                Color.white.frame(width: size * 0.56, height: size * 0.18)
            }
        case "US":
            ZStack(alignment: .topLeading) {
                bands((0..<7).map { $0 % 2 == 0 ? hex(0xB22234) : .white }, vertical: false)
                hex(0x3C3B6E).frame(width: size * 0.5, height: size * 4 / 7)
            }
        case "GB":
            ZStack {
                hex(0x012169)
                diagonals(.white, width: size * 0.2)
                diagonals(hex(0xC8102E), width: size * 0.07)
                Color.white.frame(width: size * 0.3, height: size)
                Color.white.frame(width: size, height: size * 0.3)
                hex(0xC8102E).frame(width: size * 0.18, height: size)
                hex(0xC8102E).frame(width: size, height: size * 0.18)
            }
        case "EU":
            ZStack {
                hex(0x003399)
                ForEach(0..<12, id: \.self) { index in
                    let angle = Double(index) / 12 * 2 * .pi
                    Image(ph: .star, .fill)
                        .resizable().scaledToFit()
                        .frame(width: size * 0.13, height: size * 0.13)
                        .foregroundStyle(hex(0xFFCC00))
                        .position(x: size / 2 + CGFloat(sin(angle)) * size * 0.3, y: size / 2 - CGFloat(cos(angle)) * size * 0.3)
                }
            }
        case "ET":
            ZStack {
                bands([hex(0x078930), hex(0xFCDD09), hex(0xDA121A)], vertical: false)
                Circle().fill(hex(0x0F47AF)).frame(width: size * 0.46, height: size * 0.46)
                Image(ph: .star, .fill).resizable().scaledToFit().frame(width: size * 0.26, height: size * 0.26).foregroundStyle(hex(0xFCDD09))
            }
        default:
            ZStack {
                BColor.surface
                Text(regionCode).font(.system(size: size * 0.36, weight: .semibold)).foregroundStyle(BColor.textSecondary)
            }
        }
    }

    private func diagonals(_ color: Color, width: CGFloat) -> some View {
        Path { path in
            path.move(to: .zero); path.addLine(to: CGPoint(x: size, y: size))
            path.move(to: CGPoint(x: size, y: 0)); path.addLine(to: CGPoint(x: 0, y: size))
        }
        .stroke(color, lineWidth: width)
    }
}
