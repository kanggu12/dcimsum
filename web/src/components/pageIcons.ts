import { Activity, ArrowLeftRight, Bell, Boxes, Cable, CalendarClock, ClipboardList, Columns3, GitCompare, Images, KeyRound, LayoutDashboard, ListChecks, Map as MapIcon, MapPinned, Network, Package, Ruler, ScrollText, Server, Settings, SquareTerminal, Tag, TextCursorInput, TriangleAlert, Users, UsersRound, Zap, type LucideIcon } from "lucide-react";

// The sign of each page, by its address, in the menus and in the search. Every page of the menu has one: a page without one
// left the palette with nothing to draw, and it took the whole screen down.
export const icons: Record<string, LucideIcon> = {
  "/": LayoutDashboard,
  "/plan": MapIcon,
  "/racks": Columns3,
  "/racks/find": MapPinned,
  "/racks/reserved": CalendarClock,
  "/power": Zap,
  "/photos": Images,
  "/devices": Server,
  "/monitor": Activity,
  "/issues": TriangleAlert,
  "/cables": Cable,
  "/ip": Network,
  "/drift": GitCompare,
  "/jobs": ListChecks,
  "/consoles": SquareTerminal,
  "/work": ClipboardList,
  "/clusters": Boxes,
  "/teams": UsersRound,
  "/models": Ruler,
  "/spares": Package,
  "/labels": Tag,
  "/access": KeyRound,
  "/audit": ScrollText,
  "/import": ArrowLeftRight,
  "/alerts": Bell,
  "/fields": TextCursorInput,
  "/users": Users,
  "/settings": Settings,
};
