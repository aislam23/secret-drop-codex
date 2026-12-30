import AppKit

let args = CommandLine.arguments
guard args.count == 6 || args.count >= 8 else { exit(1) }
let names = args.count == 6 ? [args[1]] : Array(args.dropFirst(6))
let batch = names.count > 1
let app = NSApplication.shared
app.setActivationPolicy(.accessory)
let menu = NSMenu()
let edit = menu.addItem(withTitle: "Edit", action: nil, keyEquivalent: "")
let actions = NSMenu(title: "Edit")
actions.addItem(withTitle: "Paste", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
actions.addItem(withTitle: "Select All", action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
edit.submenu = actions
app.mainMenu = menu
app.finishLaunching()
let alert = NSAlert()
alert.messageText = "Secret Drop  ·  " + args[1]
alert.informativeText = args[2]
alert.alertStyle = .informational
alert.icon = NSImage(systemSymbolName: "lock.fill", accessibilityDescription: "Secret Drop")

final class FormView: NSView {
    override var isFlipped: Bool { true }
}

final class FormController: NSObject, NSTextFieldDelegate {
    var fields: [NSSecureTextField] = []
    let save: NSButton
    init(save: NSButton) { self.save = save }
    func update() {
        save.isEnabled = fields.allSatisfy { !$0.stringValue.isEmpty }
    }
    func controlTextDidChange(_ notification: Notification) { update() }
    func control(_ control: NSControl, textView: NSTextView, doCommandBy command: Selector) -> Bool {
        guard let index = fields.firstIndex(where: { $0 === control }) else { return false }
        let next: Int
        switch command {
        case #selector(NSResponder.insertTab(_:)): next = index + 1
        case #selector(NSResponder.insertBacktab(_:)): next = index - 1
        default: return false
        }
        guard fields.indices.contains(next) else { return false }
        let target = fields[next]
        target.superview?.scrollToVisible(target.frame.insetBy(dx: 0, dy: -20))
        target.selectText(nil)
        return true
    }
    func controlTextDidBeginEditing(_ notification: Notification) {
        if let field = notification.object as? NSSecureTextField {
            field.superview?.scrollToVisible(field.frame.insetBy(dx: 0, dy: -20))
        }
    }
}
final class SecureField: NSSecureTextField {
    override func becomeFirstResponder() -> Bool {
        superview?.scrollToVisible(frame.insetBy(dx: 0, dy: -20))
        return super.becomeFirstResponder()
    }
}

let controller = FormController(save: alert.addButton(withTitle: args[3]))
if !batch { alert.addButton(withTitle: args[4]) }
alert.addButton(withTitle: args[5]).keyEquivalent = "\u{1b}"
let inputs = names.map { name -> NSSecureTextField in
    let rect = NSRect(x: 0, y: 0, width: 390, height: 28)
    let field = batch ? SecureField(frame: rect) : NSSecureTextField(frame: rect)
    field.font = NSFont.systemFont(ofSize: 16)
    field.setAccessibilityLabel(name)
    field.cell?.usesSingleLineMode = true
    return field
}
if batch {
    controller.fields = inputs
    let width: CGFloat = 390
    let form = FormView(frame: NSRect(x: 0, y: 0, width: width, height: 0))
    var y: CGFloat = 3
    for (index, field) in inputs.enumerated() {
        let label = NSTextField(wrappingLabelWithString: names[index])
        label.font = .monospacedSystemFont(ofSize: 12, weight: .medium)
        label.lineBreakMode = .byCharWrapping
        label.preferredMaxLayoutWidth = width - 12
        let h = max(16, ceil(label.intrinsicContentSize.height))
        label.frame = NSRect(x: 5, y: y, width: width - 12, height: h)
        form.addSubview(label)
        field.frame = NSRect(x: 5, y: y+h+4, width: width-10, height: 28)
        field.delegate = controller
        form.addSubview(field)
        if index > 0 { inputs[index-1].nextKeyView = field }
        y = field.frame.maxY + 12
    }
    form.setFrameSize(NSSize(width: width, height: y-6))
    let cap = min(312, max(126, (NSScreen.main?.visibleFrame.height ?? 700) - 384))
    if form.frame.height > cap {
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: width+16, height: cap))
        scroll.drawsBackground = false
        scroll.hasVerticalScroller = true
        scroll.autohidesScrollers = false
        scroll.documentView = form
        alert.accessoryView = scroll
    } else {
        alert.accessoryView = form
    }
    controller.update()
} else {
    alert.accessoryView = inputs[0]
}
alert.window.initialFirstResponder = inputs[0]
alert.window.level = .floating
app.activate(ignoringOtherApps: true)
#if UI_TEST
DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) {
    precondition(inputs.allSatisfy { $0.window?.isVisible == true && $0.cell is NSSecureTextFieldCell })
    precondition(alert.buttons.count == (batch ? 2 : 3))
    for (index, field) in inputs.enumerated() {
        if batch { precondition(!alert.buttons[0].isEnabled) }
        if index > 0 {
            inputs[index-1].currentEditor()?.doCommand(by: #selector(NSResponder.insertTab(_:)))
            precondition(field.currentEditor() != nil)
        }
        guard let editor = field.currentEditor() as? NSTextView else { exit(2) }
        editor.insertText("sample-Пример-628-" + String(index), replacementRange: editor.selectedRange())
        precondition(!field.visibleRect.isEmpty)
    }
    precondition(alert.buttons[0].isEnabled)
    alert.buttons[Int(ProcessInfo.processInfo.environment["BUTTON"] ?? "0")!].performClick(nil)
}
#endif
let action = alert.runModal()
var result = Data("3".utf8)
if action == .alertFirstButtonReturn {
    result = Data("1".utf8)
    result.append(try JSONEncoder().encode(inputs.map { $0.stringValue }))
} else if !batch && action == .alertSecondButtonReturn {
    result = Data("2".utf8)
}
inputs.forEach { $0.stringValue = "" }
FileHandle.standardOutput.write(result)
