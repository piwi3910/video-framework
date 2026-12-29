// Azrty Design System — component props (documentation, not type-checked). Each component's own file: components/<Name>/<Name>.d.ts.
import * as React from 'react';

// ── Button
export interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: 'primary' | 'secondary' | 'accent' | 'ghost' | 'danger';
  size?: 'sm' | 'md' | 'lg';
  /** Lucide icon name before the label */
  icon?: string;
  /** Lucide icon name after the label */
  iconRight?: string;
  block?: boolean;
  children?: React.ReactNode;
}

export declare function Button(props: ButtonProps): JSX.Element;

// ── IconButton
export interface IconButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  icon: string;
  /** Required accessible label (also tooltip) */
  label: string;
  size?: number;
}

export declare function IconButton(props: IconButtonProps): JSX.Element;

// ── Icon
export interface IconProps {
  /** Lucide icon name, e.g. "server", "cpu", "triangle-alert" */
  name: string;
  /** px, default 16 */
  size?: number;
  color?: string;
  /** Accessible label; omit for decorative icons */
  label?: string;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Icon(props: IconProps): JSX.Element;

// ── Logo
export interface LogoProps {
  /** lockup = mark + AZRTY wordmark (default); mark = disc only */
  variant?: 'lockup' | 'mark';
  /** Mark diameter in px, default 32 */
  size?: number;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Logo(props: LogoProps): JSX.Element;

// ── ProductLogo
export interface ProductLogoProps {
  /** Product (or family) name — set in caps: "Kuvryn", "NovaGrade" */
  name: string;
  /** Second word, shown in the pillar colour between rules: "Scout", "AI", "Proxy" */
  sub?: string;
  /** Short spaced mono tagline (stacked layout only): "Continuous code intelligence" */
  tagline?: string;
  /** Pillar the product belongs to; drives the sub-name and rule colours */
  pillar: 'operate' | 'build' | 'solve';
  /** Emblem PNG for dark backgrounds (pillar-recoloured, transparent) */
  emblem?: string;
  /** Emblem PNG for light backgrounds; falls back to `emblem` */
  emblemLight?: string;
  /** stacked = emblem over wordmark (splash, marketing) · horizontal = emblem left (headers) · icon = emblem tile only */
  layout?: 'stacked' | 'horizontal' | 'icon';
  /** Emblem size in px; all type scales from it. Default 160 */
  size?: number;
  className?: string;
  style?: React.CSSProperties;
}

export declare function ProductLogo(props: ProductLogoProps): JSX.Element;

// ── Checkbox
export interface CheckboxProps extends Omit<React.InputHTMLAttributes<HTMLInputElement>, 'type'> {
  label?: React.ReactNode;
  /** Secondary line under the label */
  hint?: React.ReactNode;
  /** Shows a dash (partial selection) */
  indeterminate?: boolean;
}

export declare function Checkbox(props: CheckboxProps): JSX.Element;

// ── Radio
export interface RadioProps extends Omit<React.InputHTMLAttributes<HTMLInputElement>, 'type'> {
  label?: React.ReactNode;
  hint?: React.ReactNode;
}
export interface RadioOption { value: string; label: React.ReactNode; hint?: React.ReactNode; disabled?: boolean; }
export interface RadioGroupProps {
  label?: string;
  name: string;
  /** Strings or { value, label, hint } objects */
  options: Array<string | RadioOption>;
  value?: string;
  defaultValue?: string;
  onChange?: (value: string) => void;
  /** Lay options out horizontally */
  row?: boolean;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Radio(props: RadioProps): JSX.Element;
export declare function RadioGroup(props: RadioGroupProps): JSX.Element;

// ── Switch
export interface SwitchProps extends Omit<React.InputHTMLAttributes<HTMLInputElement>, 'type'> {
  label?: React.ReactNode;
  hint?: React.ReactNode;
  /** 'start' = switch then label; 'end' = label left, switch pushed to the right edge (settings rows) */
  labelPosition?: 'start' | 'end';
}

export declare function Switch(props: SwitchProps): JSX.Element;

// ── ChartLegend
export interface ChartLegendProps {
  items: Array<{ label: string; color?: string; value?: React.ReactNode }>;
  className?: string;
  style?: React.CSSProperties;
}

export declare function ChartLegend(props: ChartLegendProps): JSX.Element;

// ── CodeBlock
export interface CodeBlockProps {
  code: string;
  /** Header label, e.g. file name or "shell" */
  title?: string;
  copyable?: boolean;
  maxHeight?: number | string;
  className?: string;
  style?: React.CSSProperties;
}

export declare function CodeBlock(props: CodeBlockProps): JSX.Element;

// ── LineChart
export interface LineChartProps {
  series: Array<{ name?: string; data: number[]; color?: string }>;
  labels?: string[];
  height?: number;
  yTicks?: number;
  format?: (v: number) => string;
  /** Area fill under first series */
  area?: boolean;
  className?: string;
  style?: React.CSSProperties;
}

export declare function LineChart(props: LineChartProps): JSX.Element;

// ── Meter
export interface MeterProps {
  value?: number;
  max?: number;
  /** Stacked segments (e.g. reserved + used) */
  segments?: Array<{ value: number; tone?: 'mint' | 'sky' | 'sky-light' | 'warn' | 'bad' }>;
  /** auto = mint, warn ≥75%, bad ≥90% */
  tone?: 'mint' | 'sky' | 'sky-light' | 'warn' | 'bad' | 'auto';
  label?: string;
  valueLabel?: string;
  size?: 'md' | 'lg';
  className?: string;
  style?: React.CSSProperties;
}

export declare function Meter(props: MeterProps): JSX.Element;

// ── Sparkline
export interface SparklineProps {
  data: number[];
  color?: string;
  height?: number;
  fill?: boolean;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Sparkline(props: SparklineProps): JSX.Element;

// ── StatCard
export interface StatCardProps {
  label: string;
  value: React.ReactNode;
  unit?: string;
  icon?: string;
  sub?: string;
  delta?: { value: string; direction?: 'up' | 'down' };
  /** Sparkline data */
  trend?: number[];
  trendColor?: string;
  className?: string;
  style?: React.CSSProperties;
}

export declare function StatCard(props: StatCardProps): JSX.Element;

// ── Table
export interface TableColumn<T = any> {
  key: string;
  label: string;
  align?: 'left' | 'right' | 'center';
  width?: number | string;
  /** Render in Geist Mono */
  mono?: boolean;
  /** First column is emphasized unless false */
  primary?: boolean;
  render?: (row: T) => React.ReactNode;
}
export interface TableProps<T = any> {
  columns: TableColumn<T>[];
  rows: T[];
  onRowClick?: (row: T) => void;
  rowKey?: string;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Table(props: TableProps): JSX.Element;

// ── Accordion
export interface AccordionItem {
  id: string;
  title: React.ReactNode;
  content: React.ReactNode;
  /** Right-aligned muted text (count, status) */
  meta?: React.ReactNode;
  icon?: string;
}
export interface AccordionProps {
  items: AccordionItem[];
  /** Allow several open at once */
  multiple?: boolean;
  /** Ids open initially */
  defaultOpen?: string[];
  className?: string;
  style?: React.CSSProperties;
}

export declare function Accordion(props: AccordionProps): JSX.Element;

// ── Carousel
export interface CarouselProps {
  /** One child per slide */
  children: React.ReactNode;
  /** Slides visible at once. Default 1 */
  perView?: number;
  /** Gap between slides in px. Default 16 */
  gap?: number;
  /** Wrap from last to first */
  loop?: boolean;
  /** Advance every N ms (marketing only; never in the console) */
  autoPlay?: number;
  /** Show "01 / 04" counter. Default true */
  showCount?: boolean;
  'aria-label'?: string;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Carousel(props: CarouselProps): JSX.Element;

// ── DropdownMenu
export interface MenuItem {
  label?: React.ReactNode;
  icon?: string;
  /** Shortcut hint, mono, right-aligned */
  kbd?: string;
  danger?: boolean;
  disabled?: boolean;
  onSelect?: () => void;
  /** Render a separator instead of an item */
  divider?: boolean;
  /** Render a mono group label instead of an item */
  heading?: string;
}
export interface DropdownMenuProps {
  /** Element that toggles the menu — usually an IconButton or secondary Button */
  trigger: React.ReactNode;
  items: MenuItem[];
  /** Align menu to the trigger's left (start) or right (end) edge */
  align?: 'start' | 'end';
  /** Force open (docs, static mocks) */
  open?: boolean;
  className?: string;
  style?: React.CSSProperties;
}

export declare function DropdownMenu(props: DropdownMenuProps): JSX.Element;

// ── Breadcrumbs
export interface Crumb { label: string; href?: string; onClick?: (e: React.MouseEvent) => void; }
export interface BreadcrumbsProps {
  /** Strings or { label, href }; the last item is the current page */
  items: Array<string | Crumb>;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Breadcrumbs(props: BreadcrumbsProps): JSX.Element;

// ── Callout
export interface CalloutProps {
  /** note (neutral, accent icon) · tip (mint tint) · warning (amber) · danger (rose) */
  kind?: 'note' | 'tip' | 'warning' | 'danger';
  title?: string;
  children: React.ReactNode;
  /** Override the Lucide icon */
  icon?: string;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Callout(props: CalloutProps): JSX.Element;

// ── CodeTabs
export interface CodeTab { label: string; code: string; }
export interface CodeTabsProps {
  /** One tab per language: curl, Python, JS… */
  tabs: CodeTab[];
  defaultValue?: string;
  copyable?: boolean;
  maxHeight?: number | string;
  className?: string;
  style?: React.CSSProperties;
}

export declare function CodeTabs(props: CodeTabsProps): JSX.Element;

// ── Heading
export interface HeadingProps {
  level?: 1 | 2 | 3;
  /** Anchor id; derived from string children when omitted */
  id?: string;
  children: React.ReactNode;
  /** Show the hover link icon (h2/h3). Default true */
  anchor?: boolean;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Heading(props: HeadingProps): JSX.Element;

// ── Kbd
export interface KbdProps {
  /** Single key */
  children?: React.ReactNode;
  /** Combination, rendered as adjacent keys: ['⌘', 'K'] */
  keys?: string[];
  className?: string;
  style?: React.CSSProperties;
}

export declare function Kbd(props: KbdProps): JSX.Element;

// ── ParamTable
export interface Param {
  name: string;
  /** "string", "integer", "enum<auto|pin>" */
  type?: string;
  required?: boolean;
  default?: string | number | boolean;
  description?: React.ReactNode;
  /** Optional VersionBadge text, e.g. "v0.9" */
  badge?: string;
  badgeKind?: 'version' | 'new' | 'beta' | 'deprecated';
}
export interface ParamTableProps {
  params: Param[];
  className?: string;
  style?: React.CSSProperties;
}

export declare function ParamTable(props: ParamTableProps): JSX.Element;

// ── VersionBadge
export interface VersionBadgeProps {
  /** "v0.9", "New", "Beta", "Deprecated in v1.2" */
  children: React.ReactNode;
  /** version = outline (default) · new = mint · beta = sky · deprecated = amber */
  kind?: 'version' | 'new' | 'beta' | 'deprecated';
  className?: string;
  style?: React.CSSProperties;
}

export declare function VersionBadge(props: VersionBadgeProps): JSX.Element;

// ── Alert
export interface AlertProps {
  tone?: 'info' | 'good' | 'warn' | 'bad';
  title?: string;
  children?: React.ReactNode;
  /** Override default Lucide icon */
  icon?: string;
  /** Trailing action, e.g. a small Button */
  action?: React.ReactNode;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Alert(props: AlertProps): JSX.Element;

// ── Badge
export interface BadgeProps {
  /** pillar = the product pillar colour (product/edition labels, not status) */
  tone?: 'good' | 'warn' | 'bad' | 'info' | 'neutral' | 'outline' | 'pillar';
  /** Leading dot */
  dot?: boolean;
  icon?: string;
  children: React.ReactNode;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Badge(props: BadgeProps): JSX.Element;

// ── EmptyState
export interface EmptyStateProps {
  icon?: string;
  title: string;
  description?: string;
  action?: React.ReactNode;
  className?: string;
  style?: React.CSSProperties;
}

export declare function EmptyState(props: EmptyStateProps): JSX.Element;

// ── DateRangePicker
export interface DateRange { from: Date; to: Date | null; }
export interface DateRangePickerProps {
  value?: DateRange;
  defaultValue?: DateRange;
  onChange?: (range: DateRange) => void;
  /** Override "today" (demos, tests) */
  today?: string | Date;
  /** Force the popover open (docs, static mocks) */
  open?: boolean;
  className?: string;
  style?: React.CSSProperties;
}

export declare function DateRangePicker(props: DateRangePickerProps): JSX.Element;

// ── TagInput
export interface TagInputProps {
  label?: string;
  hint?: string;
  value?: string[];
  defaultValue?: string[];
  onChange?: (tags: string[]) => void;
  placeholder?: string;
  /** Mono chips for identifiers (hosts, labels) */
  mono?: boolean;
  /** Native autocomplete options */
  suggestions?: string[];
  className?: string;
  style?: React.CSSProperties;
}

export declare function TagInput(props: TagInputProps): JSX.Element;

// ── Input
export interface InputProps extends Omit<React.InputHTMLAttributes<HTMLInputElement>, 'size'> {
  label?: string;
  hint?: string;
  /** Error message; turns the field red */
  error?: string;
  /** Leading Lucide icon */
  icon?: string;
  /** Use Geist Mono (IDs, paths, commands) */
  mono?: boolean;
  size?: 'sm' | 'md';
}

export declare function Input(props: InputProps): JSX.Element;

// ── Select
export interface SelectProps extends Omit<React.SelectHTMLAttributes<HTMLSelectElement>, 'size'> {
  label?: string;
  hint?: string;
  error?: string;
  options: Array<string | { value: string; label: string }>;
  size?: 'sm' | 'md';
}

export declare function Select(props: SelectProps): JSX.Element;

// ── Textarea
export interface TextareaProps extends React.TextareaHTMLAttributes<HTMLTextAreaElement> {
  label?: string;
  hint?: string;
  /** Error message; turns the field red */
  error?: string;
  /** Use Geist Mono (YAML, env vars, prompts) */
  mono?: boolean;
  /** Visible rows. Default 4 */
  rows?: number;
}

export declare function Textarea(props: TextareaProps): JSX.Element;

// ── Avatar
export interface AvatarProps {
  /** Full name; initials are derived from it */
  name: string;
  /** Photo URL; falls back to initials */
  src?: string;
  /** Diameter px. Default 32 */
  size?: number;
  /** neutral (default) · sky (AI / system actors) · pillar (current user, follows data-pillar; 'mint' is an alias) */
  tone?: 'neutral' | 'sky' | 'pillar' | 'mint';
  status?: 'online' | 'busy' | 'offline';
  className?: string;
  style?: React.CSSProperties;
}
export interface AvatarGroupProps {
  /** Names or Avatar props */
  people: Array<string | AvatarProps>;
  /** Max shown before "+N". Default 4 */
  max?: number;
  size?: number;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Avatar(props: AvatarProps): JSX.Element;
export declare function AvatarGroup(props: AvatarGroupProps): JSX.Element;

// ── Skeleton
export interface SkeletonProps {
  width?: number | string;
  /** Bar height px. Default 12 */
  height?: number;
  /** Circle of `width` diameter (avatars) */
  circle?: boolean;
  /** Render N text lines; the last is 60% wide */
  lines?: number;
  gap?: number;
  className?: string;
  style?: React.CSSProperties;
}
export interface SpinnerProps {
  /** px. Default 16 */
  size?: number;
  /** Muted text beside the spinner ("Planning placement…") */
  label?: string;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Skeleton(props: SkeletonProps): JSX.Element;
export declare function Spinner(props: SpinnerProps): JSX.Element;

// ── Sidebar
export interface SidebarProps {
  items: Array<{ id: string; label: string; icon: string; badge?: React.ReactNode }>;
  active?: string;
  onSelect?: (id: string) => void;
  workspace?: string;
  workspaces?: Array<string | { value: string; label: string }>;
  onWorkspaceChange?: (v: string) => void;
  workspaceLabel?: string;
  status?: string | null;
  user?: { name: string; role: string };
  onSignOut?: () => void;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Sidebar(props: SidebarProps): JSX.Element;

// ── Tabs
export interface TabsProps {
  items: Array<{ id: string; label: string; count?: number }>;
  value?: string;
  defaultValue?: string;
  onChange?: (id: string) => void;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Tabs(props: TabsProps): JSX.Element;

// ── Topbar
export interface TopbarProps {
  crumbs?: string[];
  live?: boolean;
  children?: React.ReactNode;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Topbar(props: TopbarProps): JSX.Element;

// ── Toast
export interface ToastProps {
  tone?: 'good' | 'warn' | 'bad' | 'info' | 'neutral';
  title?: React.ReactNode;
  /** Body text */
  children?: React.ReactNode;
  /** Override the tone's default Lucide icon */
  icon?: string;
  /** Usually one small Button */
  action?: React.ReactNode;
  onClose?: () => void;
  /** Disable the rise-in animation (docs, static mocks) */
  static?: boolean;
  className?: string;
  style?: React.CSSProperties;
}
export interface ToastStackProps { children?: React.ReactNode; }

export declare function Toast(props: ToastProps): JSX.Element;
/** Fixed bottom-right container for Toasts */
export declare function ToastStack(props: ToastStackProps): JSX.Element;

// ── Tooltip
export interface TooltipProps {
  /** Short label or explanation (one sentence max) */
  content: React.ReactNode;
  side?: 'top' | 'bottom';
  /** Optional keyboard shortcut shown in mono */
  kbd?: string;
  /** Force visible (demos, onboarding) */
  open?: boolean;
  /** The trigger — usually an IconButton */
  children: React.ReactNode;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Tooltip(props: TooltipProps): JSX.Element;

// ── Modal
export interface ModalProps {
  open?: boolean;
  title: string;
  description?: string;
  onClose?: () => void;
  children?: React.ReactNode;
  /** Footer buttons */
  actions?: React.ReactNode;
  /** Render without backdrop (previews/docs) */
  inline?: boolean;
  width?: number | string;
  className?: string;
}

export declare function Modal(props: ModalProps): JSX.Element;

// ── CommandPalette
export interface CommandItem {
  id?: string;
  label: string;
  /** Group heading (Pages, Deployments, Docs…) */
  group?: string;
  icon?: string;
  /** Muted right-aligned text (host, section) */
  hint?: string;
  /** Extra search terms */
  keywords?: string;
}
export interface CommandPaletteProps {
  open?: boolean;
  items: CommandItem[];
  onSelect?: (item: CommandItem) => void;
  onClose?: () => void;
  placeholder?: string;
  /** Render without backdrop (docs, static mocks) */
  inline?: boolean;
  defaultQuery?: string;
  className?: string;
}

export declare function CommandPalette(props: CommandPaletteProps): JSX.Element;

// ── Drawer
export interface DrawerProps {
  open?: boolean;
  title: string;
  description?: React.ReactNode;
  onClose?: () => void;
  children?: React.ReactNode;
  /** Footer actions, right-aligned */
  footer?: React.ReactNode;
  /** px or CSS width. Default 480 */
  width?: number | string;
  /** Render without backdrop/animation (docs, split views) */
  inline?: boolean;
  className?: string;
  style?: React.CSSProperties;
}
export interface PropertyListProps {
  items: Array<{ label: React.ReactNode; value: React.ReactNode; mono?: boolean }>;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Drawer(props: DrawerProps): JSX.Element;
/** Two-column label/value list for drawer and detail panes */
export declare function PropertyList(props: PropertyListProps): JSX.Element;

// ── Pagination
export interface PaginationProps {
  /** 1-based current page */
  page: number;
  pageCount: number;
  onChange?: (page: number) => void;
  /** With pageSize, shows "11–20 of 42" instead of "Page 2 of 5" */
  total?: number;
  pageSize?: number;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Pagination(props: PaginationProps): JSX.Element;

// ── SegmentedControl
export interface SegmentedOption { value: string; label?: React.ReactNode; icon?: string; }
export interface SegmentedControlProps {
  /** Strings or { value, label, icon } */
  options: Array<string | SegmentedOption>;
  value?: string;
  defaultValue?: string;
  onChange?: (value: string) => void;
  /** Geist Mono labels — time ranges, units (1h · 6h · 24h) */
  mono?: boolean;
  /** Stretch to full width, equal segments */
  block?: boolean;
  'aria-label'?: string;
  className?: string;
  style?: React.CSSProperties;
}

export declare function SegmentedControl(props: SegmentedControlProps): JSX.Element;

// ── Stepper
export interface StepItem { label: string; description?: string; }
export interface StepperProps {
  /** Strings or { label, description } */
  steps: Array<string | StepItem>;
  /** 0-based index of the current step */
  current?: number;
  className?: string;
  style?: React.CSSProperties;
}

export declare function Stepper(props: StepperProps): JSX.Element;

// ── SettingsLayout
export interface SettingsNavItem {
  id: string;
  label: string;
  /** Lucide icon (side variant) */
  icon?: string;
  /** Group heading shown above the first item of each group (side variant) */
  group?: string;
  /** Count bubble (tabs variant) */
  count?: number;
}
/**
 * Tabbed settings view: a left nav (or top tabs) switching between panes of SettingsSections.
 */
export interface SettingsLayoutProps {
  items: SettingsNavItem[];
  value?: string;
  defaultValue?: string;
  onChange?: (id: string) => void;
  /** 'side' = vertical nav left (default); 'tabs' = horizontal Tabs on top */
  variant?: 'side' | 'tabs';
  /** Pane content, or a function of the active id */
  children?: React.ReactNode | ((active: string) => React.ReactNode);
  className?: string;
  style?: React.CSSProperties;
}

export declare function SettingsLayout(props: SettingsLayoutProps): JSX.Element;

// ── SettingsSection
export interface SettingsSectionProps {
  title?: string;
  description?: React.ReactNode;
  /** SettingsRows, or form fields when `form` is set */
  children?: React.ReactNode;
  /** Actions in the footer bar, e.g. Save */
  footer?: React.ReactNode;
  /** Muted note at the left of the footer ("Last saved 2 min ago") */
  footerNote?: React.ReactNode;
  /** Stack form fields with 18px gaps instead of divided rows */
  form?: boolean;
  /** Red-tinted border for destructive settings */
  danger?: boolean;
  className?: string;
  style?: React.CSSProperties;
}
export interface SettingsRowProps {
  label: React.ReactNode;
  description?: React.ReactNode;
  /** The control, right-aligned: Switch, Select, Button… */
  children?: React.ReactNode;
  className?: string;
  style?: React.CSSProperties;
}

export declare function SettingsSection(props: SettingsSectionProps): JSX.Element;
export declare function SettingsRow(props: SettingsRowProps): JSX.Element;
