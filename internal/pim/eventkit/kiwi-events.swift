// kiwi-events reads Calendar and Reminders through EventKit, which expands recurring events and is much
// faster than scripting Calendar.app.
//
//   kiwi-events [days]     events from today for `days` days (default 1), tab separated:
//                          year month day hour minute title allDay(0|1)
//   kiwi-events reminders  incomplete reminders due today or overdue, tab separated:
//                          year month day hour minute title list   (hour and minute are -1 when only a date is set)
//
// Exit codes: 0 ok, 2 not authorized, 3 timed out waiting for the permission dialog.
import EventKit
import Foundation

func fail(_ code: Int32, _ message: String) -> Never {
    FileHandle.standardError.write((message + "\n").data(using: .utf8)!)
    exit(code)
}

let store = EKEventStore()
let sem = DispatchSemaphore(value: 0)
let remindersMode = CommandLine.arguments.count > 1 && CommandLine.arguments[1] == "reminders"
let what = remindersMode ? "Reminders" : "Calendar"
var granted = false
let answer: (Bool, Error?) -> Void = { ok, _ in
    granted = ok
    sem.signal()
}
if remindersMode { store.requestFullAccessToReminders(completion: answer) } else { store.requestFullAccessToEvents(completion: answer) }
if sem.wait(timeout: .now() + 60) == .timedOut {
    fail(3, "timed out waiting for the \(what) permission dialog")
}
guard granted else { fail(2, "NOT_AUTHORIZED: \(what) access was refused") }

let cal = Calendar.current

func clean(_ s: String) -> String {
    s.replacingOccurrences(of: "\t", with: " ").replacingOccurrences(of: "\n", with: " ")
}

if remindersMode {
    let endOfToday = cal.date(byAdding: .day, value: 1, to: cal.startOfDay(for: Date()))!
    let predicate = store.predicateForIncompleteReminders(withDueDateStarting: nil, ending: endOfToday, calendars: nil)
    store.fetchReminders(matching: predicate) { found in
        let dated = (found ?? []).compactMap { r -> (EKReminder, DateComponents, Date)? in
            guard let dc = r.dueDateComponents, let due = cal.date(from: dc) else { return nil }
            return (r, dc, due)
        }
        for (r, dc, _) in dated.sorted(by: { $0.2 < $1.2 }) {
            let line = [dc.year ?? 0, dc.month ?? 0, dc.day ?? 0, dc.hour ?? -1, dc.minute ?? -1].map(String.init).joined(separator: "\t")
            print("\(line)\t\(clean(r.title ?? "(no title)"))\t\(clean(r.calendar.title))")
        }
        sem.signal()
    }
    sem.wait()
    exit(0)
}

let start = cal.startOfDay(for: Date())
// Optional first argument: how many days to look ahead (default 1 = today only).
let days = CommandLine.arguments.count > 1 ? (Int(CommandLine.arguments[1]) ?? 1) : 1
let end = cal.date(byAdding: .day, value: days, to: start)!
let predicate = store.predicateForEvents(withStart: start, end: end, calendars: nil)
for e in store.events(matching: predicate).sorted(by: { $0.startDate < $1.startDate }) {
    if e.status == .canceled { continue }
    if let me = e.attendees?.first(where: { $0.isCurrentUser }), me.participantStatus == .declined { continue }
    let c = cal.dateComponents([.year, .month, .day, .hour, .minute], from: e.startDate)
    let title = clean(e.title ?? "(no title)")
    print("\(c.year!)\t\(c.month!)\t\(c.day!)\t\(c.hour!)\t\(c.minute!)\t\(title)\t\(e.isAllDay ? 1 : 0)")
}
