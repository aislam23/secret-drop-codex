import AppKit

guard CommandLine.arguments.count == 6 else { exit(1) }
let args = CommandLine.arguments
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
let input = NSSecureTextField(frame: NSRect(x: 0, y: 0, width: 390, height: 28))
input.font = NSFont.systemFont(ofSize: 16)
input.setAccessibilityLabel(args[1])
input.cell?.usesSingleLineMode = true
alert.accessoryView = input
alert.addButton(withTitle: args[3])
alert.addButton(withTitle: args[4])
alert.addButton(withTitle: args[5]).keyEquivalent = "\u{1b}"
alert.window.initialFirstResponder = input
alert.window.level = .floating
app.activate(ignoringOtherApps: true)
#if UI_TEST
DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) {
    precondition(input.window?.isVisible == true && input.cell is NSSecureTextFieldCell)
    input.stringValue = "sample-Пример-628"
    alert.buttons[Int(ProcessInfo.processInfo.environment["BUTTON"] ?? "0")!].performClick(nil)
}
#endif
let action = alert.runModal()
var result = "3"
if action == .alertFirstButtonReturn { result = "1" + input.stringValue }
if action == .alertSecondButtonReturn { result = "2" }
input.stringValue = ""
FileHandle.standardOutput.write(Data(result.utf8))
