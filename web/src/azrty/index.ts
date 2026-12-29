import './globals';
import './bundle.js';
import { createElement, useId } from 'react';
import type { FunctionComponent, JSX, ReactNode } from 'react';
import type * as DS from './components.d.ts';

type Namespace = typeof DS & { __errors?: { path: string; error: string }[] };

const ds = (globalThis as unknown as { AzrtyDesignSystem_c1ca7a: Namespace }).AzrtyDesignSystem_c1ca7a;
if (ds.__errors?.length) console.error('Azrty design system failed to load some components', ds.__errors);

/** The bundle derives ids from the label, so two "Name" fields on one page would clash. */
function withId<P extends { id?: string }>(component: (props: P) => JSX.Element) {
  return function Field(props: P) {
    const id = useId();
    return createElement(component as FunctionComponent<P>, { ...props, id: props.id ?? id });
  };
}

export const Button = ds.Button;
export const IconButton = ds.IconButton;
export const Icon = ds.Icon;
export const Logo = ds.Logo;
export const Checkbox = ds.Checkbox;
export const Switch = ds.Switch;
export const CodeBlock = ds.CodeBlock;
export const Meter = ds.Meter;
export const Table = ds.Table as <T>(props: DS.TableProps<T>) => JSX.Element;
export const DropdownMenu = ds.DropdownMenu;
export const Accordion = ds.Accordion;
export const Alert = ds.Alert;
export const Badge = ds.Badge;
export const EmptyState = ds.EmptyState;
export const Input = withId(ds.Input);
export const Select = withId(ds.Select);
export const Textarea = withId(ds.Textarea);
export const Skeleton = ds.Skeleton;
export const Spinner = ds.Spinner;
export const Tabs = ds.Tabs;
/** Crumbs are rendered as they are, so links work too. */
export const Topbar = ds.Topbar as (props: Omit<DS.TopbarProps, 'crumbs'> & { crumbs?: ReactNode[] }) => JSX.Element;
export const Toast = ds.Toast;
export const ToastStack = ds.ToastStack;
export const Modal = ds.Modal;
export const Drawer = ds.Drawer;
export const PropertyList = ds.PropertyList;
export const SegmentedControl = ds.SegmentedControl;
export const SettingsSection = ds.SettingsSection;

export type BadgeTone = NonNullable<DS.BadgeProps['tone']>;
export type TableColumn<T> = DS.TableColumn<T>;
