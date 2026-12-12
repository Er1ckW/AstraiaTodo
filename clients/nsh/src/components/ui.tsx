import { Button, Checkbox, Select, Switch } from "nsh/base";
import type { SelectItem } from "nsh/base";
import { Text, View } from "nsh";
import type { JSX, StyleProp, ViewStyle } from "nsh";

export interface ThemedSelectProps {
  testID?: string;
  items: SelectItem[];
  value: string | null;
  placeholder?: string;
  accessibilityLabel?: string;
  class?: string;
  triggerClass?: string;
  onChange: (value: string | null) => void;
}

export function ThemedSelect(props: ThemedSelectProps) {
  const currentTitle = () =>
    props.items.find((it) => it.value === props.value)?.title ??
    props.placeholder ??
    "请选择";

  return (
    <Select
      testID={props.testID}
      items={props.items}
      value={props.value}
      accessibilityLabel={props.accessibilityLabel ?? props.placeholder}
      class={props.class}
      popupClass="rounded-md border border-border bg-card shadow-md py-1 max-h-60"
      listClass="flex-col"
      itemClass="px-3 py-1.5 text-xs text-foreground hover:bg-muted focus:bg-muted selected:font-semibold"
      onChange={(e) => props.onChange(e.value)}
      trigger={
        <View
          class={
            props.triggerClass ??
            "px-2.5 py-1.5 rounded-md border border-border bg-card flex-row items-center justify-between gap-2"
          }
        >
          <Text class="text-xs text-foreground">{currentTitle()}</Text>
          <Text class="text-[10px] text-muted-foreground">▾</Text>
        </View>
      }
    />
  );
}

export interface ThemedSwitchProps {
  testID?: string;
  checked: boolean;
  label?: string;
  disabled?: boolean;
  accessibilityLabel?: string;
  onChange: (checked: boolean) => void;
}

export function ThemedSwitch(props: ThemedSwitchProps) {
  return (
    <Switch
      testID={props.testID}
      checked={props.checked}
      disabled={props.disabled}
      accessibilityLabel={props.accessibilityLabel ?? props.label}
      class="flex-row items-center gap-2"
      trackClass="w-9 h-5 rounded-full p-0.5 bg-muted border border-border checked:bg-primary checked:border-primary justify-center"
      thumbClass="w-3.5 h-3.5 rounded-full bg-background checked:translate-x-4 transition-transform"
      onChange={(e) => props.onChange(e.checked)}
    >
      <If when={Boolean(props.label)}>
        <Text class="text-xs text-foreground">{props.label}</Text>
      </If>
    </Switch>
  );
}

export interface ThemedCheckboxProps {
  testID?: string;
  checked: boolean;
  label?: string;
  disabled?: boolean;
  accessibilityLabel?: string;
  onChange: (checked: boolean) => void;
}

export function ThemedCheckbox(props: ThemedCheckboxProps) {
  return (
    <Checkbox
      testID={props.testID}
      checked={props.checked}
      disabled={props.disabled}
      accessibilityLabel={props.accessibilityLabel ?? props.label}
      hitSlop={4}
      class="flex-row items-center gap-2"
      indicatorClass="w-4 h-4 rounded border border-border bg-card checked:bg-primary checked:border-primary items-center justify-center"
      onChange={(e) => props.onChange(e.checked)}
      indicator={
        <If when={props.checked}>
          <Text class="text-[10px] font-bold text-primary-foreground">✓</Text>
        </If>
      }
    >
      <If when={Boolean(props.label)}>
        <Text class="text-xs text-foreground">{props.label}</Text>
      </If>
    </Checkbox>
  );
}

export function Pill(props: {
  testID?: string;
  text: string;
  bg?: string;
  color?: string;
  onPress?: () => void;
  style?: StyleProp<ViewStyle>;
}) {
  const inner = (
    <View
      testID={props.onPress ? undefined : props.testID}
      class="px-2 py-0.5 rounded-full"
      style={[
        props.bg ? { backgroundColor: props.bg } : undefined,
        props.style,
      ]}
    >
      <Text
        class="text-[11px] font-medium"
        style={props.color ? { color: props.color } : undefined}
      >
        {props.text}
      </Text>
    </View>
  );

  if (props.onPress) {
    return (
      <Button testID={props.testID} onPress={props.onPress}>
        {inner}
      </Button>
    );
  }
  return inner;
}

export function Divider() {
  return <View class="h-[1px] bg-border w-full" />;
}

export function SmallActionButton(props: {
  testID?: string;
  label: string;
  variant?: "default" | "primary" | "danger";
  disabled?: boolean;
  onPress: () => void;
}) {
  const cls =
    props.variant === "primary"
      ? "px-2.5 py-1 rounded-md bg-primary disabled:opacity-50"
      : props.variant === "danger"
        ? "px-2.5 py-1 rounded-md border border-destructive/40 bg-destructive/10 disabled:opacity-50"
        : "px-2.5 py-1 rounded-md border border-border bg-card hover:bg-muted disabled:opacity-50";
  const textCls =
    props.variant === "primary"
      ? "text-xs font-medium text-primary-foreground"
      : props.variant === "danger"
        ? "text-xs font-medium text-destructive"
        : "text-xs font-medium text-foreground";

  return (
    <Button
      testID={props.testID}
      disabled={props.disabled}
      class={cls}
      onPress={props.onPress}
    >
      <Text class={textCls}>{props.label}</Text>
    </Button>
  );
}

export function SectionHeader(props: { title: string; right?: JSX.Element }) {
  return (
    <View class="flex-row items-center justify-between gap-2">
      <Text class="text-xs font-semibold text-muted-foreground">{props.title}</Text>
      {props.right}
    </View>
  );
}
