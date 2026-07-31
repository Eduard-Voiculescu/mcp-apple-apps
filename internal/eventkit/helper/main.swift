import EventKit
import Foundation

// One request on stdin, one response on stdout, then exit. The server spawns a
// process per call; that costs about 40ms against operations measured in
// milliseconds, and it avoids owning a long-lived process's lifecycle.

func emit(_ response: Response) -> Never {
    let encoder = JSONEncoder()
    guard let data = try? encoder.encode(response) else {
        FileHandle.standardOutput.write(Data(#"{"ok":false,"error":{"kind":"internal","message":"cannot encode response"}}"#.utf8))
        exit(1)
    }
    FileHandle.standardOutput.write(data)

    exit(response.ok ? 0 : 1)
}

func requestConsent(to store: EKEventStore) -> Bool {
    var granted = false
    let gate = DispatchSemaphore(value: 0)
    store.requestFullAccessToReminders { ok, _ in
        granted = ok
        gate.signal()
    }
    gate.wait()

    return granted
}

let input = FileHandle.standardInput.readDataToEndOfFile()
guard let request = try? JSONDecoder().decode(Request.self, from: input) else {
    emit(.failure(.invalid("cannot read the request as JSON")))
}

let eventStore = EKEventStore()
guard requestConsent(to: eventStore) else {
    emit(.failure(.permissionDenied))
}

let store = Store(store: eventStore)
let args = request.args ?? Args()

do {
    switch request.op {
    case "list_lists":
        emit(.success(store.lists()))
    case "create_list":
        emit(.success(try store.createList(name: args.name)))
    case "update_list":
        emit(.success(try store.updateList(id: args.id, name: args.name)))
    case "delete_list":
        try store.deleteList(id: args.id)
        emit(.success(nil))
    case "list_reminders":
        emit(.success(try store.listReminders(args: args)))
    case "create_reminder":
        emit(.success(try store.createReminder(args: args)))
    case "update_reminder":
        emit(.success(try store.updateReminder(args: args)))
    case "delete_reminder":
        try store.deleteReminder(id: args.id)
        emit(.success(nil))
    default:
        emit(.failure(.invalid("unknown operation \(request.op)")))
    }
} catch let failure as Failure {
    emit(.failure(failure))
} catch {
    emit(.failure(.invalid(error.localizedDescription)))
}
