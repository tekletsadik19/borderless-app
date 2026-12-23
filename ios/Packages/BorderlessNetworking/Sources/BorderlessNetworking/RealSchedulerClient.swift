import BorderlessAPI
import Connect
import Foundation

/// Talks to the real `scheduler.v1.SchedulerService`: standing sends (`RecurringClient`) and rate alerts
/// (`RateAlertsClient`). The service has no edit or skip call, so changing a plan creates the new one first and
/// then cancels the old one; a plan that could not be created is never half-cancelled.
///
/// The service keeps no rate history, so the chart has only today's rate. The live rate comes from `rate`
/// (the quotes service pricing one euro).
public actor RealSchedulerClient: RecurringClient, RateAlertsClient {
    private nonisolated let client: any Borderless_Scheduler_V1_SchedulerServiceClientInterface
    private nonisolated let token: (@Sendable () async throws -> String)?
    private nonisolated let recipients: any RecipientsClient
    private nonisolated let rate: @Sendable () async throws -> Double

    public init(client: Connect.ProtocolClientInterface, recipients: any RecipientsClient, rate: @escaping @Sendable () async throws -> Double, token: (@Sendable () async throws -> String)? = nil) {
        self.client = Borderless_Scheduler_V1_SchedulerServiceClient(client: client)
        self.recipients = recipients
        self.rate = rate
        self.token = token
    }

    private nonisolated func headers() async throws -> Connect.Headers {
        guard let token else { return [:] }
        do { return ["Authorization": ["Bearer \(try await token())"]] } catch { throw RecurringError.notFound }
    }

    // MARK: Recurring

    public func schedules() async throws -> [RecurringSchedule] {
        let plans = try Self.unwrap(await client.listPlans(request: Borderless_Scheduler_V1_ListPlansRequest(), headers: try await headers())).plans
        let names = Dictionary(uniqueKeysWithValues: try await recipients.list().map { ($0.id, $0.displayName) })
        let live = (try? await rate()) ?? 0
        return plans.filter { $0.status != .cancelled }.compactMap { plan in names[plan.recipientID].map { Self.schedule(plan, name: $0, rate: live) } }
            .sorted { $0.nextRun < $1.nextRun }
    }

    public func create(recipientID: String, recipientName: String, amount: Money, frequency: RecurringFrequency, key: String) async throws -> RecurringSchedule {
        try await createPlan(recipientID: recipientID, name: recipientName, amount: amount, frequency: frequency, firstRun: frequency.nextRun(after: Date()), key: key)
    }

    public func update(id: String, frequency: RecurringFrequency) async throws -> RecurringSchedule {
        let old = try await find(id)
        let replacement = try await createPlan(recipientID: old.recipientID, name: old.recipientName, amount: old.amount, frequency: frequency, firstRun: frequency.nextRun(after: Date()), key: UUID().uuidString)
        try await cancel(id: id)
        return replacement
    }

    public func setPaused(id: String, paused: Bool) async throws -> RecurringSchedule {
        let old = try await find(id)
        let live = (try? await rate()) ?? 0
        if paused {
            var request = Borderless_Scheduler_V1_PausePlanRequest(); request.planID = id
            return Self.schedule(try Self.unwrap(await client.pausePlan(request: request, headers: try await headers())).plan, name: old.recipientName, rate: live)
        }
        var request = Borderless_Scheduler_V1_ResumePlanRequest(); request.planID = id
        return Self.schedule(try Self.unwrap(await client.resumePlan(request: request, headers: try await headers())).plan, name: old.recipientName, rate: live)
    }

    public func skipNext(id: String) async throws -> RecurringSchedule {
        let old = try await find(id)
        let replacement = try await createPlan(recipientID: old.recipientID, name: old.recipientName, amount: old.amount, frequency: old.frequency, firstRun: old.frequency.nextRun(after: old.nextRun), key: UUID().uuidString)
        try await cancel(id: id)
        return replacement
    }

    public func cancel(id: String) async throws {
        var request = Borderless_Scheduler_V1_CancelPlanRequest(); request.planID = id
        _ = try Self.unwrap(await client.cancelPlan(request: request, headers: try await headers()))
    }

    private func find(_ id: String) async throws -> RecurringSchedule {
        guard let found = try await schedules().first(where: { $0.id == id }) else { throw RecurringError.notFound }
        return found
    }

    private func createPlan(recipientID: String, name: String, amount: Money, frequency: RecurringFrequency, firstRun: Date, key: String) async throws -> RecurringSchedule {
        var request = Borderless_Scheduler_V1_CreatePlanRequest()
        request.recipientID = recipientID
        request.sendAmount = Self.proto(amount)
        if case .monthly = frequency { request.frequency = .monthly } else { request.frequency = .weekly }
        request.purpose = "family"
        request.firstRunUnix = Int64(firstRun.timeIntervalSince1970)
        request.idempotencyKey = key
        let plan = try Self.unwrap(await client.createPlan(request: request, headers: try await headers())).plan
        return Self.schedule(plan, name: name, rate: (try? await rate()) ?? 0)
    }

    // MARK: Rate alerts

    public func alerts() async throws -> [RateAlert] {
        let live = try await liveRate()
        let list = try Self.unwrapAlert(await client.listRateAlerts(request: Borderless_Scheduler_V1_ListRateAlertsRequest(), headers: try await headers())).alerts
        return list.map { RateAlert(id: $0.alertID, sendCurrency: "EUR", receiveCurrency: "ETB", targetRate: $0.targetRate, currentRate: live, isActive: !$0.fired, createdAt: Date()) }
    }

    public func create(sendCurrency: String, receiveCurrency: String, targetRate: Double) async throws -> RateAlert {
        var request = Borderless_Scheduler_V1_CreateRateAlertRequest()
        request.targetRate = targetRate
        request.notifyWhenAbove = true
        let alert = try Self.unwrapAlert(await client.createRateAlert(request: request, headers: try await headers())).alert
        return RateAlert(id: alert.alertID, sendCurrency: "EUR", receiveCurrency: "ETB", targetRate: alert.targetRate, currentRate: try await liveRate(), isActive: !alert.fired, createdAt: Date())
    }

    public func update(id: String, targetRate: Double) async throws -> RateAlert {
        let created = try await create(sendCurrency: "EUR", receiveCurrency: "ETB", targetRate: targetRate)
        try await delete(id: id)
        return created
    }

    public func delete(id: String) async throws {
        var request = Borderless_Scheduler_V1_DeleteRateAlertRequest(); request.alertID = id
        _ = try Self.unwrapAlert(await client.deleteRateAlert(request: request, headers: try await headers()))
    }

    public func history(sendCurrency: String, receiveCurrency: String, days: Int) async throws -> RateHistory {
        let live = try await liveRate()
        return RateHistory(pair: "\(sendCurrency)\(receiveCurrency)", points: [RateDataPoint(date: Date(), rate: live)], low: live, high: live, current: live)
    }

    private func liveRate() async throws -> Double {
        do { return try await rate() } catch { throw RateAlertError.network }
    }

    // MARK: Mapping

    static func schedule(_ plan: Borderless_Scheduler_V1_Plan, name: String, rate: Double) -> RecurringSchedule {
        let next = Date(timeIntervalSince1970: TimeInterval(plan.nextRunUnix))
        let calendar = Calendar.current
        let frequency: RecurringFrequency = plan.frequency == .monthly
            ? .monthly(day: min(calendar.component(.day, from: next), 28))
            : .weekly(weekday: calendar.component(.weekday, from: next))
        let amount = Money(minorUnits: plan.sendAmount.minorUnits, currency: plan.sendAmount.currencyCode)
        let status: ScheduleStatus = switch plan.status { case .paused: .paused; case .cancelled: .cancelled; default: .active }
        return RecurringSchedule(id: plan.planID, recipientID: plan.recipientID, recipientName: name, amount: amount,
                                 estimate: .etb(Int64((Double(amount.minorUnits) * rate).rounded())), frequency: frequency, status: status, nextRun: next)
    }

    static func proto(_ money: Money) -> Borderless_Common_V1_Money {
        var value = Borderless_Common_V1_Money()
        value.currencyCode = money.currency
        value.minorUnits = money.minorUnits
        return value
    }

    private static func unwrap<T>(_ response: ResponseMessage<T>) throws -> T {
        guard let message = response.message else { throw RecurringError.notFound }
        return message
    }

    private static func unwrapAlert<T>(_ response: ResponseMessage<T>) throws -> T {
        if let error = response.error {
            switch error.code {
            case .notFound: throw RateAlertError.notFound
            default: throw RateAlertError.network
            }
        }
        guard let message = response.message else { throw RateAlertError.network }
        return message
    }
}
