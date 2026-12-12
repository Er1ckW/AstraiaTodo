import {
  horizontalSizeClass,
  keymap,
  mount,
  signal,
  Storage,
  Text,
  View,
  windowSize,
} from "nsh";
import {
  Button,
  ResizablePanel,
  ResizablePanelGroup,
  Sheet,
  TitleBar,
} from "nsh/base";
import { Window } from "nsh/desktop";
import { AstraiaClient } from "astraia-nsh-native";
import { CalendarView } from "./src/components/CalendarView";
import { DialogsAndPalette } from "./src/components/DialogsAndPalette";
import { InspectorPane } from "./src/components/InspectorPane";
import { SettingsView } from "./src/components/SettingsView";
import { Sidebar } from "./src/components/Sidebar";
import { TasksView } from "./src/components/TasksView";
import { SmallActionButton } from "./src/components/ui";
import { createAppStore, type AppStore } from "./src/store";
import { JEWEL, usePalette } from "./src/theme";

interface LaunchConfig {
  dbPath?: string;
  configPath?: string;
  nowIso?: string;
  fastArgon2?: boolean;
  seedConflict?: boolean;
}

function normalizePath(dir: string, leaf: string): string {
  return dir.endsWith("/") ? `${dir}${leaf}` : `${dir}/${leaf}`;
}

async function initStoreFromLaunch(): Promise<AppStore> {
  let rawLaunch: string | null = null;
  try {
    rawLaunch = await Storage.getItem("astraia.launch");
  } catch {
    rawLaunch = null;
  }

  let dbPath = "";
  let configPath = "";
  let nowIso = "";
  let fastArgon2 = false;
  let seedConflict = false;

  if (rawLaunch) {
    try {
      const parsed = JSON.parse(rawLaunch) as LaunchConfig;
      dbPath = parsed.dbPath ?? "";
      configPath = parsed.configPath ?? "";
      nowIso = parsed.nowIso ?? "";
      fastArgon2 = Boolean(parsed.fastArgon2);
      seedConflict = Boolean(parsed.seedConflict);
    } catch {
      // Fallback to default dataDir when launch payload is malformed
    }
  } else {
    const dataDir = typeof process !== "undefined" ? process.dataDir : null;
    if (dataDir) {
      dbPath = normalizePath(dataDir, "astraia-client.db");
      configPath = normalizePath(dataDir, "config.json");
    } else {
      dbPath = ":memory:";
    }
  }

  if (!dbPath && !configPath) {
    dbPath = ":memory:";
  }

  const client = new AstraiaClient(dbPath, configPath, nowIso, fastArgon2);
  if (seedConflict) {
    try {
      client.seedSampleConflictForTestJson("");
    } catch {
      // Best-effort seed for conflict UI tests
    }
  }
  return createAppStore(client, nowIso);
}

function CompactBottomTabBar(props: { store: AppStore }) {
  const store = props.store;
  const pal = () => usePalette();

  const tabs: Array<{ id: string; label: string; badge?: () => number }> = [
    { id: "today", label: "今日", badge: () => store.todayCount() },
    { id: "inbox", label: "收件箱", badge: () => store.inboxCount() },
    { id: "calendar", label: "日程" },
    { id: "all", label: "全部" },
    { id: "settings", label: "设置", badge: () => store.conflictCount() },
  ];

  return (
    <View
      testID="mobile-tabbar"
      class="border-t border-border bg-card flex-row items-center justify-around px-1 pt-1.5"
      style={{ paddingBottom: "env(safe-area-inset-bottom)" }}
    >
      {tabs.map((tab) => {
        const isActive = () => store.navId() === tab.id;
        return (
          <Button
            testID={`mobile-tab-${tab.id}`}
            class="flex-1 py-1.5 rounded-lg items-center justify-center gap-0.5"
            style={
              isActive()
                ? { backgroundColor: pal().selectedRowBg }
                : undefined
            }
            onPress={() =>
              tab.id === "settings"
                ? store.openSettings(0)
                : store.navigate(tab.id)
            }
          >
            <Text
              class={
                isActive()
                  ? "text-xs font-bold text-primary"
                  : "text-xs text-muted-foreground"
              }
            >
              {tab.badge && tab.badge() > 0
                ? `${tab.label} (${tab.badge()})`
                : tab.label}
            </Text>
          </Button>
        );
      })}
    </View>
  );
}

function WorkspaceShell(props: { store: AppStore }) {
  const store = props.store;

  const isCompact = () =>
    horizontalSizeClass() === "compact" || windowSize().width < 760;

  keymap.bind("mod+k", () => {
    store.paletteOpen.update((v) => !v);
  });
  keymap.bind("mod+,", () => {
    if (store.navId() === "settings") {
      store.closeSettings();
    } else {
      store.openSettings(0);
    }
  });
  keymap.bind("mod+\\", () => {
    store.toggleInspector();
  });
  keymap.bind("mod+r", () => {
    if (store.vaultUnlocked()) {
      void store.syncNowAsync();
    } else {
      store.openSettings(1);
    }
  });
  keymap.bind("mod+n", () => {
    if (store.navId() === "calendar") {
      store.openNewEventModal(store.calFocusDate(), "18:00", "20:00", false);
    } else if (store.navId() === "completed" || store.navId() === "settings") {
      store.navigate("today");
    }
  });

  function renderMainContent(compact: boolean) {
    return (
      <If
        when={store.navId() === "settings"}
        else={
          <If
            when={store.navId() === "calendar"}
            else={<TasksView store={store} isCompact={compact} />}
          >
            <CalendarView store={store} isCompact={compact} />
          </If>
        }
      >
        <SettingsView store={store} />
      </If>
    );
  }

  return (
    <View
      testID="app-shell"
      class="flex-1 flex-col bg-background"
      style={{
        paddingTop: "env(safe-area-inset-top)",
        paddingRight: "env(safe-area-inset-right)",
        paddingLeft: "env(safe-area-inset-left)",
      }}
    >
      <If
        when={!isCompact()}
        else={
          /* Compact / Mobile Shell */
          <View testID="mobile-shell" class="flex-1 flex-col bg-background">
            <View class="px-3 py-2 border-b border-border bg-muted/20 flex-row items-center justify-between gap-2">
              <View class="flex-row items-center gap-2">
                <SmallActionButton
                  testID="btn-mobile-drawer"
                  label="☰ 清单"
                  onPress={() => store.mobileDrawerOpen.set(true)}
                />
                <View
                  class="w-2.5 h-2.5 rounded-full"
                  style={{ backgroundColor: JEWEL.gold }}
                />
                <Text class="text-sm font-bold text-foreground">
                  {store.currentNavTitle()}
                </Text>
              </View>
              <View class="flex-row items-center gap-1.5">
                <If when={store.navId() === "calendar"}>
                  <SmallActionButton
                    testID="btn-mobile-dock-toggle"
                    label={store.mobileDockOpen() ? "隐藏待排期" : "待排期池"}
                    onPress={() => store.mobileDockOpen.update((v) => !v)}
                  />
                </If>
                <SmallActionButton
                  testID="btn-mobile-palette"
                  label="⌘K"
                  onPress={() => store.paletteOpen.set(true)}
                />
              </View>
            </View>

            <View class="flex-1">{renderMainContent(true)}</View>

            <CompactBottomTabBar store={store} />

            {/* Mobile Left Drawer Sheet */}
            <Sheet
              testID="sheet-mobile-drawer"
              open={store.mobileDrawerOpen()}
              side="left"
              closeOnBackdropPress
              closeOnEscape
              onOpenChange={(e) => store.mobileDrawerOpen.set(e.open)}
              backdropClass="bg-black/40"
              popupClass="w-[270px] h-full bg-background border-r border-border"
            >
              <Sidebar store={store} isCompactDrawer />
            </Sheet>

            {/* Mobile Bottom Inspector Sheet */}
            <Sheet
              testID="sheet-mobile-inspector"
              open={store.mobileInspectorOpen()}
              side="bottom"
              detents={["medium", "large"]}
              grabber
              grabberClass="w-10 h-1 rounded-full bg-muted-foreground/40 self-center my-2"
              closeOnSwipe
              closeOnBackdropPress
              closeOnEscape
              onOpenChange={(e) => store.mobileInspectorOpen.set(e.open)}
              backdropClass="bg-black/40"
              popupClass="h-[72%] bg-background rounded-t-2xl border-t border-border"
            >
              <InspectorPane store={store} isCompact />
            </Sheet>
          </View>
        }
      >
        {/* Regular / Desktop 3-Pane Things-Style Workspace */}
        <View testID="desktop-shell" class="flex-1 flex-col bg-background">
          <TitleBar class="h-9 px-3 border-b border-border bg-muted/20 flex-row items-center justify-between">
            <View class="flex-row items-center gap-2">
              <Text class="text-xs font-semibold text-foreground">AstraiaTodo</Text>
              <Text class="text-[11px] text-muted-foreground">
                Rust E2EE Local-First · nsh
              </Text>
            </View>
            <View class="flex-row items-center gap-2">
              <Text class="text-[11px] text-muted-foreground">
                {`${store.syncStatus()} · 待推 ${store.pendingCount()}`}
              </Text>
            </View>
          </TitleBar>

          <ResizablePanelGroup
            axis="horizontal"
            class="flex-1"
            handleClass="w-[1px] bg-border"
          >
            <ResizablePanel size={225} minSize={180} maxSize={300} fixed>
              <Sidebar store={store} />
            </ResizablePanel>

            <ResizablePanel minSize={420} class="flex-1">
              {renderMainContent(false)}
            </ResizablePanel>

            <ResizablePanel
              size={320}
              minSize={260}
              maxSize={440}
              fixed
              visible={store.showInspector() && store.navId() !== "settings"}
            >
              <InspectorPane store={store} />
            </ResizablePanel>
          </ResizablePanelGroup>
        </View>
      </If>

      <DialogsAndPalette store={store} isCompact={isCompact()} />
    </View>
  );
}

function App() {
  const storeSig = signal<AppStore | null>(null);
  const bootErr = signal<string | null>(null);

  void initStoreFromLaunch()
    .then((s) => storeSig.set(s))
    .catch((err) => bootErr.set(String(err)));

  return (
    <If
      when={storeSig()}
      else={
        <View class="flex-1 items-center justify-center bg-background p-6">
          <Text class="text-sm text-muted-foreground">
            {bootErr() ? `启动失败: ${bootErr()}` : "正在初始化本地加密数据库…"}
          </Text>
        </View>
      }
    >
      {(s) => <WorkspaceShell store={s()} />}
    </If>
  );
}

mount(() => (
  <Window
    id="main"
    title="AstraiaTodo"
    defaultSize={{ width: 1280, height: 820 }}
    minSize={{ width: 390, height: 560 }}
    titleBar={{ style: "hidden", height: 36 }}
    backdrop="sidebar"
    restoreBounds
  >
    <App />
  </Window>
));
