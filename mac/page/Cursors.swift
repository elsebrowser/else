import AppKit

@MainActor
extension NSCursor {
    private static let hidden = NSCursor(image: NSImage(size: NSSize(width: 1, height: 1)), hotSpot: .zero)

    // Returns the cursor for a CSS keyword. macOS has no public cursors for the
    // others, such as help, wait and move, which get an arrow.
    static func css(_ name: String) -> NSCursor {
        switch name {
        case "none": return hidden
        case "pointer": return .pointingHand
        case "text": return .iBeam
        case "vertical-text": return .iBeamCursorForVerticalLayout
        case "crosshair", "cell": return .crosshair
        case "grab": return .openHand
        case "grabbing": return .closedHand
        case "not-allowed", "no-drop": return .operationNotAllowed
        case "copy": return .dragCopy
        case "alias": return .dragLink
        case "context-menu": return .contextualMenu
        case "e-resize", "w-resize", "ew-resize", "col-resize": return .resizeLeftRight
        case "n-resize", "s-resize", "ns-resize", "row-resize": return .resizeUpDown
        default: break
        }
        guard #available(macOS 15, *) else { return .arrow }
        switch name {
        case "zoom-in": return .zoomIn
        case "zoom-out": return .zoomOut
        case "ne-resize", "sw-resize", "nesw-resize": return .frameResize(position: .topRight, directions: .all)
        case "nw-resize", "se-resize", "nwse-resize": return .frameResize(position: .topLeft, directions: .all)
        default: return .arrow
        }
    }
}
