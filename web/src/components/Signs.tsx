// The small pictures that say what kind of thing a row or a pane is of, in the tone of the words that stand back: a list
// is looked through by shape before its words are read. The kinds of devices have theirs in KindIcon.tsx.
import {
  Archive,
  ArrowDownToLine,
  ArrowRightLeft,
  ArrowUpFromLine,
  Ban,
  BellRing,
  Cable,
  CalendarClock,
  CalendarDays,
  ChartNoAxesCombined,
  Check,
  CircleCheck,
  CircleQuestionMark,
  CircuitBoard,
  ClipboardList,
  Cpu,
  Dot,
  Download,
  DraftingCompass,
  EthernetPort,
  Fan,
  FileDown,
  Gauge,
  Globe,
  Hand,
  HardDrive,
  Hash,
  Hourglass,
  KeyRound,
  Link2,
  List,
  LogIn,
  LogOut,
  Mail,
  MemoryStick,
  MessageSquare,
  Monitor,
  Network,
  Package,
  Pencil,
  Play,
  Plug,
  PlugZap,
  Plus,
  Power,
  Radar,
  RectangleEllipsis,
  RefreshCw,
  ScrollText,
  Server,
  ServerCog,
  Share2,
  ShieldCheck,
  SlidersHorizontal,
  Smartphone,
  SquareTerminal,
  StickyNote,
  Tag,
  Thermometer,
  Ticket,
  ToggleRight,
  Trash2,
  TriangleAlert,
  Type,
  Undo2,
  Unplug,
  UserRound,
  Users,
  Warehouse,
  Webhook,
  Wrench,
  Zap,
  type LucideIcon,
} from "lucide-react";

const signs = {
  // What a credential is: a key, words to type, and whose they are.
  credential: { ssh_key: KeyRound, ssh_password: RectangleEllipsis, bmc: ServerCog, snmp_v2c: EthernetPort, snmp_v3: EthernetPort },
  // What a rule is for: the way in it chooses a credential of.
  purpose: { ssh: SquareTerminal, bmc: ServerCog, snmp: EthernetPort, snmp_write: Plug },
  job: { collect: RefreshCw, power: Power, put_back: Undo2, scan: Radar, netbox: Network },
  work: { install: ArrowDownToLine, move: ArrowRightLeft, remove: ArrowUpFromLine, other: ClipboardList },
  step: { install: ArrowDownToLine, move: ArrowRightLeft, remove: ArrowUpFromLine, connect: Cable, disconnect: Unplug, note: StickyNote },
  settings: { install: Warehouse, collect: RefreshCw, power: Power, energy: Zap, console: SquareTerminal, access: KeyRound, auth: UserRound, backup: Archive, retention: Hourglass, reliability: ChartNoAxesCombined, health: Gauge, import: FileDown, servers: ServerCog },
  // What the machine is made of.
  facts: { system: Server, power: PlugZap, cooling: Fan, room: Thermometer, cpu: Cpu, memory: MemoryStick, storage: HardDrive, gpu: CircuitBoard, infiniband: Share2 },
  // What goes back to its maker.
  part: { device: Server, power_supply: PlugZap, disk: HardDrive, memory: MemoryStick, gpu: CircuitBoard, nic: EthernetPort, cpu: Cpu, raid: ServerCog, fan: Fan, board: CircuitBoard, module: Cable, other: Package },
  field: { text: Type, number: Hash, date: CalendarDays, choice: List, boolean: ToggleRight, link: Link2 },
  // What a cause is of, what is done about it, and the lines of the timeline of a root cause analysis.
  cause: { hardware: Server, firmware: CircuitBoard, software: SquareTerminal, config: SlidersHorizontal, network: Network, power: Zap, cooling: Fan, work: Hand, capacity: Gauge, design: DraftingCompass, external: Globe, unknown: CircleQuestionMark },
  remedy: { fix: Wrench, prevent: ShieldCheck, detect: BellRing },
  entry: { issue_opened: TriangleAlert, issue_acked: Check, issue_closed: CircleCheck, log: ScrollText, change: Pencil, power: Power, work: ClipboardList, window: CalendarClock, note: StickyNote },
  channel: { email: Mail, webhook: Webhook, ntfy: BellRing, pagerduty: BellRing, jira: Ticket, servicenow: Ticket },
} satisfies Record<string, Record<string, LucideIcon>>;

const fallback: Record<keyof typeof signs, LucideIcon> = { credential: KeyRound, purpose: KeyRound, job: RefreshCw, work: ClipboardList, step: Dot, settings: Tag, facts: Server, field: Type, channel: MessageSquare, part: Package, cause: CircleQuestionMark, remedy: Wrench, entry: Dot };

export function Sign({ of, kind, size = 14, className = "" }: { of: keyof typeof signs; kind: string; size?: number; className?: string }) {
  const Icon = (signs[of] as Record<string, LucideIcon>)[kind] ?? fallback[of];
  return <Icon size={size} aria-hidden="true" className={`flex-none text-ink-3 ${className}`} />;
}

// What was done, for the audit log. What takes something away is the one that stands out among them, by its shape.
const deeds: [RegExp, LucideIcon][] = [
  [/^(create|token|setup|found|put)$/, Plus],
  [/^(delete|revoke|forget_secrets)$/, Trash2],
  [/^login$/, LogIn],
  [/^logout$/, LogOut],
  [/^(password|credential)$/, KeyRound],
  [/^(second_step_|recovery_codes$)/, Smartphone],
  [/^(move|readdress|layout|order)$/, ArrowRightLeft],
  [/^power_/, Power],
  [/^circuit$/, Plug],
  [/^console_/, SquareTerminal],
  [/^kvm_/, Monitor],
  [/^(run|start|try|test|snmp_try|snmp_walk)$/, Play],
  [/^download$/, Download],
  [/^(done|acknowledge|accept|drift_accept|reach_confirm|settle|approved|closed|finish)$/, Check],
  [/^sent$/, ArrowUpFromLine],
  [/^received$/, ArrowDownToLine],
  [/^requested$/, Mail],
  [/^note$/, StickyNote],
  [/^(undo|restore|unacknowledge|unmark|resend)$/, Undo2],
  [/^(cancel|end)$/, Ban],
  [/^connect$/, Cable],
  [/^ticket$/, Ticket],
  [/^match$/, Users],
];

export function DeedSign({ action }: { action: string }) {
  const Icon = deeds.find(([re]) => re.test(action))?.[1] ?? Pencil;
  return <Icon size={14} aria-hidden="true" className="flex-none text-ink-3" />;
}
