import Connect
import Foundation

/// The one place a Connect client is built, so every real client talks the
/// same protocol the backend's HTTP front serves (unary, binary protobuf).
public enum ConnectTransport {
    public static func client(baseURL: URL) -> any Connect.ProtocolClientInterface {
        // Ephemeral: no disk cache or cookies for credential traffic.
        let configuration = URLSessionConfiguration.ephemeral
        configuration.timeoutIntervalForRequest = 20
        return ProtocolClient(
            httpClient: URLSessionHTTPClient(configuration: configuration),
            config: ProtocolClientConfig(
                host: baseURL.absoluteString,
                networkProtocol: .connect,
                codec: ProtoCodec()
            )
        )
    }
}
