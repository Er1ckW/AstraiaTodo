import { Scroll, signal, Text, View } from "nsh";
import { Button } from "nsh/base";
import type { AppStore } from "../store";
import { JEWEL, usePalette } from "../theme";
import { listKindLabel } from "../types";

export function Sidebar(props: { store: AppStore; isCompactDrawer?: boolean }) {
  const store = props.store;
  const listsOpen = signal(true);
  const tagsOpen = signal(true);
  const pal = () => usePalette();

  function NavRow(rowProps: {
    testID: string;
    id: string;
    dotColor: string;
    label: string;
    badge?: number;
    suffix?: string;
    onDelete?: () => void;
    deleteTestID?: string;
  }) {
    const isSel = () => store.navId() === rowProps.id;
    return (
      <View
        class="flex-row items-center justify-between gap-1 rounded-md px-2 py-1.5"
        style={isSel() ? { backgroundColor: pal().selectedRowBg } : undefined}
      >
        <Button
          testID={rowProps.testID}
          selected={isSel()}
          class="flex-1 flex-row items-center justify-between gap-2"
          onPress={() => store.navigate(rowProps.id)}
        >
          <View class="flex-row items-center gap-2 flex-1">
            <View
              class="w-2 h-2 rounded-full"
              style={{ backgroundColor: rowProps.dotColor }}
            />
            <Text class="text-sm text-foreground">{rowProps.label}</Text>
          </View>
          <View class="flex-row items-center gap-1.5">
            <If when={Boolean(rowProps.suffix)}>
              <Text class="text-[11px] text-muted-foreground">{rowProps.suffix}</Text>
            </If>
            <If when={(rowProps.badge ?? 0) > 0}>
              <View
                class="px-1.5 py-0.5 rounded-full"
                style={{ backgroundColor: pal().pillBg }}
              >
                <Text class="text-[11px] font-medium text-foreground">
                  {`${rowProps.badge}`}
                </Text>
              </View>
            </If>
          </View>
        </Button>
        <If when={Boolean(rowProps.onDelete)}>
          <Button
            testID={rowProps.deleteTestID}
            class="px-1.5 py-0.5 rounded hover:bg-destructive/15"
            accessibilityLabel={`删除 ${rowProps.label}`}
            onPress={() => rowProps.onDelete?.()}
          >
            <Text class="text-[11px] text-muted-foreground">×</Text>
          </Button>
        </If>
      </View>
    );
  }

  return (
    <View class="flex-1 flex-col bg-muted/20 border-r border-border">
      {/* Header & Command Palette trigger */}
      <View class="p-3 border-b border-border flex-col gap-2">
        <View class="flex-row items-center justify-between px-1">
          <View class="flex-row items-center gap-2">
            <View
              class="w-3 h-3 rounded-full"
              style={{ backgroundColor: JEWEL.gold }}
            />
            <Text class="text-[15px] font-bold text-foreground">AstraiaTodo</Text>
          </View>
          <If when={Boolean(props.isCompactDrawer)}>
            <Button
              testID="btn-close-drawer"
              class="px-2 py-0.5 rounded border border-border bg-card"
              onPress={() => store.mobileDrawerOpen.set(false)}
            >
              <Text class="text-xs text-foreground">收起</Text>
            </Button>
          </If>
        </View>

        <Button
          testID="btn-command-palette"
          class="w-full px-2.5 py-1.5 rounded-lg border border-border bg-background flex-row items-center justify-between"
          onPress={() => store.paletteOpen.set(true)}
        >
          <Text class="text-xs text-muted-foreground">快速跳转 / 命令</Text>
          <Text class="text-[11px] text-muted-foreground">⌘K</Text>
        </Button>
      </View>

      {/* Scrollable navigation */}
      <Scroll class="flex-1" contentClass="p-2.5 flex-col gap-4">
        <View class="flex-col gap-0.5">
          <Text class="text-[11px] font-semibold text-muted-foreground px-2 pb-1">
            规划视图
          </Text>
          <NavRow
            testID="nav-today"
            id="today"
            dotColor={JEWEL.gold}
            label="今日"
            badge={store.todayCount()}
          />
          <NavRow
            testID="nav-inbox"
            id="inbox"
            dotColor={JEWEL.blue}
            label="收件箱"
            badge={store.inboxCount()}
          />
          <NavRow
            testID="nav-calendar"
            id="calendar"
            dotColor={JEWEL.coral}
            label="日程与时间块"
          />
          <NavRow
            testID="nav-all"
            id="all"
            dotColor={JEWEL.teal}
            label="全部待办"
          />
          <NavRow
            testID="nav-completed"
            id="completed"
            dotColor={JEWEL.green}
            label="已完成"
          />
        </View>

        {/* Lists & Calendars */}
        <View class="flex-col gap-1">
          <Button
            class="px-2 py-1 flex-row items-center justify-between"
            onPress={() => listsOpen.update((v) => !v)}
          >
            <Text class="text-[11px] font-semibold text-muted-foreground">
              清单与日历
            </Text>
            <Text class="text-[11px] text-muted-foreground">
              {listsOpen() ? "▾" : "▸"}
            </Text>
          </Button>
          <If when={listsOpen()}>
            <View class="flex-col gap-0.5">
              <Each of={store.lists()} key={(l) => l.id}>
                {(list) => (
                  <NavRow
                    testID={`nav-list-${list().id}`}
                    id={`list:${list().id}`}
                    dotColor={list().color ?? JEWEL.blue}
                    label={list().title}
                    suffix={listKindLabel(list().kind)}
                    deleteTestID={`btn-delete-list-${list().id}`}
                    onDelete={() =>
                      store.deleteEntityWithUndo("list", list().id, list().title)
                    }
                  />
                )}
              </Each>
              <Button
                testID="btn-open-new-list"
                class="px-2 py-1.5 rounded-md hover:bg-muted items-start"
                onPress={() => store.newListOpen.set(true)}
              >
                <Text class="text-xs text-primary font-medium">+ 新建清单</Text>
              </Button>
            </View>
          </If>
        </View>

        {/* Tags */}
        <View class="flex-col gap-1">
          <Button
            class="px-2 py-1 flex-row items-center justify-between"
            onPress={() => tagsOpen.update((v) => !v)}
          >
            <Text class="text-[11px] font-semibold text-muted-foreground">
              标签
            </Text>
            <Text class="text-[11px] text-muted-foreground">
              {tagsOpen() ? "▾" : "▸"}
            </Text>
          </Button>
          <If when={tagsOpen()}>
            <View class="flex-col gap-0.5">
              <Each of={store.tags()} key={(t) => t.id}>
                {(tg) => (
                  <NavRow
                    testID={`nav-tag-${tg().id}`}
                    id={`tag:${tg().id}`}
                    dotColor={tg().color ?? JEWEL.green}
                    label={`#${tg().name}`}
                    deleteTestID={`btn-delete-tag-${tg().id}`}
                    onDelete={() =>
                      store.deleteEntityWithUndo("tag", tg().id, `#${tg().name}`)
                    }
                  />
                )}
              </Each>
              <Button
                testID="btn-open-new-tag"
                class="px-2 py-1.5 rounded-md hover:bg-muted items-start"
                onPress={() => store.newTagOpen.set(true)}
              >
                <Text class="text-xs text-primary font-medium">+ 新建标签</Text>
              </Button>
            </View>
          </If>
        </View>
      </Scroll>

      {/* Footer Settings Button */}
      <View class="p-2.5 border-t border-border">
        <Button
          testID="nav-settings"
          selected={store.navId() === "settings"}
          class="w-full px-2.5 py-2 rounded-lg flex-row items-center justify-between gap-2"
          style={
            store.navId() === "settings"
              ? { backgroundColor: pal().selectedRowBg }
              : undefined
          }
          onPress={() => store.openSettings(0)}
        >
          <View class="flex-col gap-0.5 flex-1">
            <Text class="text-sm font-medium text-foreground">设置</Text>
            <Text testID="sidebar-sync-status" class="text-[11px] text-muted-foreground">
              {`${store.syncStatus()} · 待推 ${store.pendingCount()}`}
            </Text>
          </View>
          <If when={store.conflictCount() > 0}>
            <View
              testID="sidebar-conflict-badge"
              class="px-1.5 py-0.5 rounded-full bg-destructive"
            >
              <Text class="text-[11px] font-semibold text-white">
                {`${store.conflictCount()}`}
              </Text>
            </View>
          </If>
        </Button>
      </View>
    </View>
  );
}
