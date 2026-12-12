import { Clipboard, Scroll, signal, Text, View } from "nsh";
import { Button, DiffView, Input, Tab, Tabs } from "nsh/base";
import type { AppStore } from "../store";
import { JEWEL, usePalette } from "../theme";
import type { WorkdayICSRule, WorkdayPreviewDay, WorkdayProfile } from "../types";
import {
  Divider,
  Pill,
  SmallActionButton,
  ThemedSelect,
  ThemedSwitch,
} from "./ui";

const WEEK_CHIPS = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"] as const;

function splitKeywordsCSV(raw: string): string[] {
  return raw
    .replace(/，/g, ",")
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
}

export function SettingsView(props: { store: AppStore }) {
  const store = props.store;
  const pal = () => usePalette();

  // Sync / E2EE local inputs
  const serverUrlInput = signal(store.config().server_url);
  const authTokenInput = signal(store.config().auth_token);
  const passwordInput = signal("");
  const recoveryInput = signal("");

  // ICS local inputs
  const subTitleInput = signal("");
  const subUrlInput = signal("");

  // Conflicts DiffView layout
  const diffLayout = signal<"split" | "unified">("split");

  // Workday profile editor signals
  const wpEditId = signal("");
  const wpName = signal("");
  const wpMode = signal<"weekly" | "shift_cycle">("weekly");
  const wpWeekly = signal<number[]>([1, 2, 3, 4, 5]);
  const wpAnchor = signal(store.todayStr());
  const wpPattern = signal("WWWWOO");
  const wpDefault = signal(false);
  const wpIcsRules = signal<WorkdayICSRule[]>([]);
  const wpExtraHolidays = signal<string[]>([]);
  const wpExtraWorkdays = signal<string[]>([]);
  const wpNewHoliday = signal("");
  const wpNewWorkday = signal("");
  const wpPreviewDays = signal<WorkdayPreviewDay[]>([]);

  function buildDraftProfile(): WorkdayProfile {
    return {
      id: wpEditId(),
      name: wpName().trim() || "自定义工作日历",
      mode: wpMode(),
      weekly_workdays: [...wpWeekly()].sort((a, b) => a - b),
      shift_anchor_date: wpAnchor().trim() || store.todayStr(),
      shift_pattern: wpPattern().trim() || "WWWWOO",
      ics_rules: wpIcsRules(),
      extra_holidays: wpExtraHolidays(),
      extra_workdays: wpExtraWorkdays(),
      is_default: wpDefault(),
      deleted: false,
    };
  }

  function refreshWorkdayPreview() {
    wpPreviewDays.set(
      store.previewWorkdayCalendar(buildDraftProfile(), store.todayStr(), 14),
    );
  }

  function loadWorkdayIntoEditor(p: WorkdayProfile) {
    wpEditId.set(p.id);
    wpName.set(p.name);
    wpMode.set(p.mode === "shift_cycle" ? "shift_cycle" : "weekly");
    wpWeekly.set([...p.weekly_workdays]);
    wpAnchor.set(p.shift_anchor_date || store.todayStr());
    wpPattern.set(p.shift_pattern || "WWWWOO");
    wpDefault.set(p.is_default);
    wpIcsRules.set([...p.ics_rules]);
    wpExtraHolidays.set([...p.extra_holidays]);
    wpExtraWorkdays.set([...p.extra_workdays]);
    refreshWorkdayPreview();
  }

  function resetWorkdayEditor() {
    wpEditId.set("");
    wpName.set("");
    wpMode.set("weekly");
    wpWeekly.set([1, 2, 3, 4, 5]);
    wpAnchor.set(store.todayStr());
    wpPattern.set("WWWWOO");
    wpDefault.set(store.workdayProfiles().length === 0);
    wpIcsRules.set([]);
    wpExtraHolidays.set([]);
    wpExtraWorkdays.set([]);
    refreshWorkdayPreview();
  }

  refreshWorkdayPreview();

  return (
    <View testID="settings-view" class="flex-1 flex-col bg-background">
      {/* Header */}
      <View class="px-5 py-3 border-b border-border flex-row items-center justify-between gap-2 flex-wrap">
        <View class="flex-row items-center gap-3">
          <SmallActionButton
            testID="btn-settings-back"
            label="← 返回"
            onPress={() => store.closeSettings()}
          />
          <View class="flex-col">
            <Text class="text-lg font-bold text-foreground">设置</Text>
            <Text class="text-[11px] text-muted-foreground">
              外观、服务端同步、ICS 订阅、冲突处理及个性化工作日历 (⌘,)
            </Text>
          </View>
        </View>
        <Pill
          text={store.syncStatus()}
          bg={pal().pillBg}
          color={JEWEL.blue}
        />
      </View>

      {/* Tabs */}
      <View class="px-4 py-1.5 border-b border-border bg-muted/20 flex-row items-center justify-between gap-2 flex-wrap">
        <Tabs
          orientation="horizontal"
          class="flex-row items-center gap-1 flex-wrap"
          indicatorClass="bottom-0 h-[2px] bg-primary"
        >
          {(
            [
              [0, "外观与偏好"],
              [1, "服务器与同步"],
              [2, "ICS 订阅"],
              [3, "冲突副本"],
              [4, "工作日历"],
            ] as const
          ).map(([idx, lbl]) => (
            <Tab
              testID={`settings-tab-${idx}`}
              selected={store.settingsTab() === idx}
              class="px-3 py-1.5 rounded-md"
              onPress={() => store.settingsTab.set(idx)}
            >
              <Text
                class={
                  store.settingsTab() === idx
                    ? "text-xs font-semibold text-primary"
                    : "text-xs text-foreground"
                }
              >
                {lbl}
              </Text>
            </Tab>
          ))}
        </Tabs>

        <If when={store.conflictCount() > 0}>
          <SmallActionButton
            testID="btn-settings-jump-conflicts"
            label={`待处理冲突 (${store.conflictCount()})`}
            variant="danger"
            onPress={() => store.settingsTab.set(3)}
          />
        </If>
      </View>

      <Scroll class="flex-1" contentClass="p-5 flex-col gap-4 max-w-[820px]">
        {/* Tab 0: Appearance */}
        <If when={store.settingsTab() === 0}>
          <View class="flex-col gap-4">
            <View class="p-4 rounded-xl border border-border bg-card flex-col gap-3">
              <Text class="text-sm font-bold text-foreground">外观与配色</Text>
              <View class="flex-row items-center gap-2">
                {(
                  [
                    ["system", "跟随系统"],
                    ["light", "浅色"],
                    ["dark", "深色"],
                  ] as const
                ).map(([mode, lbl]) => (
                  <Button
                    testID={`btn-theme-${mode}`}
                    class="px-3 py-1.5 rounded-md border border-border"
                    style={
                      store.themePreference() === mode
                        ? { backgroundColor: pal().selectedRowBg }
                        : undefined
                    }
                    onPress={() => store.setTheme(mode)}
                  >
                    <Text class="text-xs font-medium text-foreground">
                      {lbl}
                    </Text>
                  </Button>
                ))}
              </View>
            </View>

            <View class="p-4 rounded-xl border border-border bg-card flex-col gap-3">
              <Text class="text-sm font-bold text-foreground">工作区与日历布局</Text>
              <ThemedSwitch
                testID="switch-pref-inspector"
                checked={store.showInspector()}
                label="默认显示右侧详情栏 (⌘\\)"
                onChange={() => store.toggleInspector()}
              />
              <View class="flex-row items-center gap-2">
                <Text class="text-xs text-muted-foreground">默认日历视图:</Text>
                {(
                  [
                    ["month", "月视图"],
                    ["week", "周视图"],
                    ["day", "日视图"],
                  ] as const
                ).map(([m, lbl]) => (
                  <Button
                    testID={`btn-pref-cal-${m}`}
                    class="px-2.5 py-1 rounded border border-border"
                    style={
                      store.calViewMode() === m
                        ? { backgroundColor: pal().selectedRowBg }
                        : undefined
                    }
                    onPress={() => store.setCalViewMode(m, true)}
                  >
                    <Text class="text-xs text-foreground">{lbl}</Text>
                  </Button>
                ))}
              </View>
            </View>

            <View class="p-4 rounded-xl border border-border bg-card flex-col gap-1.5">
              <Text class="text-sm font-bold text-foreground">
                本地存储与节点状态
              </Text>
              <Text class="text-xs text-muted-foreground">
                {`数据库路径: ${store.dbPath() || ":memory:"}`}
              </Text>
              <Text class="text-xs text-muted-foreground">
                {`本地节点 ID: ${store.clientId()} · 游标 #${store.lastPulledSeq()} · 待推送 ${store.pendingCount()} 条`}
              </Text>
            </View>
          </View>
        </If>

        {/* Tab 1: Sync & E2EE */}
        <If when={store.settingsTab() === 1}>
          <View class="flex-col gap-4">
            <View class="p-4 rounded-xl border border-border bg-card flex-col gap-3">
              <Text class="text-sm font-bold text-foreground">同步服务端连接</Text>
              <Input
                testID="input-server-url"
                class="px-3 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
                placeholder="http://127.0.0.1:8080"
                value={serverUrlInput()}
                onChange={(e) => serverUrlInput.set(e.value)}
              />
              <Input
                testID="input-server-token"
                masked
                class="px-3 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
                placeholder="预共享 Bearer Token"
                value={authTokenInput()}
                onChange={(e) => authTokenInput.set(e.value)}
              />
              <View class="flex-row items-center gap-2">
                <SmallActionButton
                  testID="btn-save-server-settings"
                  label="保存服务端配置"
                  onPress={() =>
                    store.saveServerSettings(serverUrlInput(), authTokenInput())
                  }
                />
                <Text class="text-xs text-primary">{store.syncStatus()}</Text>
              </View>
            </View>

            <View class="p-4 rounded-xl border border-border bg-card flex-col gap-3">
              <Text class="text-sm font-bold text-foreground">
                端到端加密库 (E2EE)
              </Text>
              <Text class="text-xs text-muted-foreground">
                双层密钥包：Argon2id + XChaCha20-Poly1305 保护主数据密钥与恢复密钥
              </Text>
              <Input
                testID="input-vault-password"
                masked
                class="px-3 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
                placeholder="输入主密码…"
                value={passwordInput()}
                onChange={(e) => passwordInput.set(e.value)}
              />
              <View class="flex-row items-center gap-2 flex-wrap">
                <SmallActionButton
                  testID="btn-create-vault"
                  label={store.syncing() ? "派生中..." : "创建新加密库"}
                  variant="primary"
                  disabled={store.syncing()}
                  onPress={() => {
                    store.saveServerSettings(serverUrlInput(), authTokenInput());
                    void store.createVaultAsync(passwordInput()).then((ok) => {
                      if (ok) passwordInput.set("");
                    });
                  }}
                />
                <SmallActionButton
                  testID="btn-unlock-password"
                  label="主密码解锁"
                  disabled={store.syncing()}
                  onPress={() => {
                    store.saveServerSettings(serverUrlInput(), authTokenInput());
                    void store
                      .unlockVaultAsync(passwordInput(), false)
                      .then((ok) => {
                        if (ok) passwordInput.set("");
                      });
                  }}
                />
              </View>

              <If when={store.generatedRecoveryKey().length > 0}>
                <View
                  testID="recovery-key-card"
                  class="p-3 rounded-lg border border-border bg-muted/40 flex-col gap-1.5"
                >
                  <Text class="text-[11px] font-semibold text-foreground">
                    新生成恢复密钥（请离线备份）：
                  </Text>
                  <Text testID="text-recovery-key" class="text-xs text-foreground">
                    {store.generatedRecoveryKey()}
                  </Text>
                  <View class="flex-row">
                    <SmallActionButton
                      testID="btn-copy-recovery-key"
                      label="复制恢复密钥"
                      onPress={() => {
                        void Clipboard.writeText(store.generatedRecoveryKey());
                        store.showToast("已复制恢复密钥");
                      }}
                    />
                  </View>
                </View>
              </If>

              <View class="flex-row items-center gap-2">
                <Input
                  testID="input-recovery-key"
                  class="flex-1 px-3 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
                  placeholder="XXXX-XXXX-... 恢复密钥"
                  value={recoveryInput()}
                  onChange={(e) => recoveryInput.set(e.value)}
                />
                <SmallActionButton
                  testID="btn-unlock-recovery"
                  label="恢复密钥解锁"
                  disabled={store.syncing()}
                  onPress={() => {
                    void store
                      .unlockVaultAsync(recoveryInput(), true)
                      .then((ok) => {
                        if (ok) recoveryInput.set("");
                      });
                  }}
                />
              </View>
            </View>

            <View class="p-4 rounded-xl border border-border bg-card flex-col gap-2.5">
              <Text class="text-sm font-bold text-foreground">增量同步与快照</Text>
              <Text class="text-xs text-muted-foreground">
                {`本地节点: ${store.clientId()} · 游标 #${store.lastPulledSeq()} · 待推送 ${store.pendingCount()} 条`}
              </Text>
              <Text testID="text-last-sync-summary" class="text-xs text-muted-foreground">
                {store.lastSyncSummary()}
              </Text>
              <View class="flex-row items-center gap-2">
                <SmallActionButton
                  testID="btn-settings-sync-now"
                  label="立即同步"
                  variant="primary"
                  disabled={store.syncing()}
                  onPress={() => void store.syncNowAsync()}
                />
                <SmallActionButton
                  testID="btn-settings-upload-snapshot"
                  label="上传加密快照"
                  disabled={store.syncing()}
                  onPress={() => void store.uploadSnapshotAsync()}
                />
              </View>
            </View>
          </View>
        </If>

        {/* Tab 2: ICS Subscriptions */}
        <If when={store.settingsTab() === 2}>
          <View class="p-4 rounded-xl border border-border bg-card flex-col gap-3">
            <Text class="text-sm font-bold text-foreground">外部 ICS 日历订阅</Text>
            <Text class="text-xs text-muted-foreground">
              仅订阅配置走 HLC 同步；解析后的公共赛程/节假日仅存本地缓存表，零同步流量
            </Text>

            <View class="flex-row items-center gap-2 flex-wrap">
              <Input
                testID="input-sub-title"
                class="w-40 px-2.5 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
                placeholder="订阅名称"
                value={subTitleInput()}
                onChange={(e) => subTitleInput.set(e.value)}
              />
              <Input
                testID="input-sub-url"
                class="flex-1 min-w-[200px] px-2.5 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
                placeholder="https:// 或 webcal:// .ics 地址"
                value={subUrlInput()}
                onChange={(e) => subUrlInput.set(e.value)}
              />
              <SmallActionButton
                testID="btn-add-sub"
                label="添加"
                variant="primary"
                onPress={() => {
                  const t = subTitleInput().trim();
                  const u = subUrlInput().trim();
                  if (!t || !u) {
                    store.showToast("请填写订阅名称与 URL");
                    return;
                  }
                  subTitleInput.set("");
                  subUrlInput.set("");
                  void store.createSubscriptionAsync(t, u);
                }}
              />
            </View>

            <If
              when={store.subscriptions().length > 0}
              else={
                <Text class="text-xs text-muted-foreground py-2">
                  暂无 ICS 外部订阅，可在上方添加或加载示例赛程。
                </Text>
              }
            >
              <View class="flex-col gap-2">
                <Each of={store.subscriptions()} key={(s) => s.id}>
                  {(sub) => (
                    <View class="p-2.5 rounded-lg border border-border bg-background flex-row items-center justify-between gap-2">
                      <ThemedSwitch
                        checked={sub().enabled}
                        onChange={(on) =>
                          store.updateEntityFields(
                            "calendar_subscription",
                            sub().id,
                            { enabled: on },
                          )
                        }
                      />
                      <View class="flex-1 flex-col">
                        <Text class="text-xs font-semibold text-foreground">
                          {sub().title}
                        </Text>
                        <Text class="text-[11px] text-muted-foreground">
                          {sub().url}
                        </Text>
                      </View>
                      <SmallActionButton
                        label="删除"
                        variant="danger"
                        onPress={() =>
                          store.deleteEntityWithUndo(
                            "calendar_subscription",
                            sub().id,
                            sub().title,
                          )
                        }
                      />
                    </View>
                  )}
                </Each>
              </View>
            </If>

            <View class="flex-row items-center gap-2 flex-wrap">
              <SmallActionButton
                testID="btn-seed-sample-ics"
                label="加载示例 F1 & NBA 赛程缓存"
                onPress={() => store.seedSampleIcs()}
              />
              <SmallActionButton
                testID="btn-refresh-all-subs"
                label="立即刷新全部订阅"
                onPress={() => void store.refreshAllSubscriptionsAsync()}
              />
            </View>
          </View>
        </If>

        {/* Tab 3: Conflicts DiffView */}
        <If when={store.settingsTab() === 3}>
          <View class="p-4 rounded-xl border border-border bg-card flex-col gap-3">
            <View class="flex-row items-center justify-between gap-2 flex-wrap">
              <View class="flex-col">
                <Text class="text-sm font-bold text-foreground">
                  备注冲突副本处理
                </Text>
                <Text class="text-xs text-muted-foreground">
                  双端离线并发编辑同一长文本备注时，落败方原文本地保留在此，可用 DiffView 对比合并
                </Text>
              </View>
              <SmallActionButton
                testID="btn-diff-layout-toggle"
                label={`对比视图: ${diffLayout() === "split" ? "并排 split" : "统一 unified"}`}
                onPress={() =>
                  diffLayout.update((l) => (l === "split" ? "unified" : "split"))
                }
              />
            </View>

            <If
              when={store.conflicts().length > 0}
              else={
                <View
                  testID="conflicts-empty-state"
                  class="p-6 rounded-lg border border-border bg-muted/20 items-center"
                >
                  <Text class="text-xs text-muted-foreground">
                    当前没有待处理的冲突副本。
                  </Text>
                </View>
              }
            >
              <View class="flex-col gap-3">
                <Each of={store.conflicts()} key={(c) => c.id}>
                  {(cc) => (
                    <View
                      testID={`conflict-card-${cc().id}`}
                      class="p-3 rounded-lg border border-border bg-background flex-col gap-2.5"
                    >
                      <View class="flex-row items-center justify-between gap-2 flex-wrap">
                        <Text class="text-xs font-semibold text-foreground">
                          {`任务: ${cc().task_title} · 落败 HLC ${cc().losing_hlc}`}
                        </Text>
                        <View class="flex-row items-center gap-1.5 flex-wrap">
                          <SmallActionButton
                            testID={`btn-conflict-keep-${cc().id}`}
                            label="保留当前版本"
                            onPress={() =>
                              store.resolveConflict(cc().id, "keep_current")
                            }
                          />
                          <SmallActionButton
                            testID={`btn-conflict-use-${cc().id}`}
                            label="采用冲突副本"
                            onPress={() =>
                              store.resolveConflict(cc().id, "use_losing")
                            }
                          />
                          <SmallActionButton
                            testID={`btn-conflict-merge-${cc().id}`}
                            label="追加合并两者"
                            variant="primary"
                            onPress={() =>
                              store.resolveConflict(cc().id, "append_merge")
                            }
                          />
                        </View>
                      </View>

                      <DiffView
                        testID={`conflict-diffview-${cc().id}`}
                        oldValue={cc().current_notes}
                        newValue={cc().losing_value}
                        layout={diffLayout()}
                        inline="word"
                        style={{ height: 210 }}
                      />
                    </View>
                  )}
                </Each>
              </View>
            </If>
          </View>
        </If>

        {/* Tab 4: Workday Profiles */}
        <If when={store.settingsTab() === 4}>
          <View class="flex-col gap-4">
            {/* Existing Profiles */}
            <View class="p-4 rounded-xl border border-border bg-card flex-col gap-3">
              <View class="flex-row items-center justify-between gap-2">
                <View class="flex-col flex-1">
                  <Text class="text-sm font-bold text-foreground">
                    个性化工作日历方案
                  </Text>
                  <Text class="text-xs text-muted-foreground">
                    零硬编码，支持周休日、轮班排班周期、ICS 节假日/调休订阅与个人覆写
                  </Text>
                </View>
                <SmallActionButton
                  testID="btn-new-workday-profile"
                  label="+ 新建方案"
                  onPress={resetWorkdayEditor}
                />
              </View>

              <If
                when={store.workdayProfiles().length > 0}
                else={
                  <Text class="text-xs text-muted-foreground">
                    尚未创建自定义方案，默认使用周一至周五作为工作日。
                  </Text>
                }
              >
                <Each of={store.workdayProfiles()} key={(p) => p.id}>
                  {(wp) => (
                    <View
                      testID={`workday-item-${wp().id}`}
                      class="p-2.5 rounded-lg border border-border bg-background flex-row items-center justify-between gap-2 flex-wrap"
                    >
                      <View class="flex-row items-center gap-2 flex-1">
                        <Text class="text-xs font-semibold text-foreground">
                          {wp().name}
                        </Text>
                        <If when={wp().is_default}>
                          <Pill text="默认" bg={pal().pillBg} color={JEWEL.blue} />
                        </If>
                        <Text class="text-[11px] text-muted-foreground">
                          {wp().mode === "shift_cycle"
                            ? `排班 ${wp().shift_pattern}`
                            : `每周 ${wp().weekly_workdays.map((d) => WEEK_CHIPS[d] ?? "").join("、")}`}
                        </Text>
                      </View>
                      <View class="flex-row items-center gap-1.5">
                        <If when={!wp().is_default}>
                          <SmallActionButton
                            label="设为默认"
                            onPress={() =>
                              store.saveWorkdayProfile({
                                ...wp(),
                                is_default: true,
                              })
                            }
                          />
                        </If>
                        <SmallActionButton
                          label="编辑"
                          onPress={() => loadWorkdayIntoEditor(wp())}
                        />
                        <SmallActionButton
                          label="删除"
                          variant="danger"
                          onPress={() => store.deleteWorkdayProfile(wp().id)}
                        />
                      </View>
                    </View>
                  )}
                </Each>
              </If>
            </View>

            {/* Profile Editor */}
            <View class="p-4 rounded-xl border border-border bg-card flex-col gap-3">
              <Text class="text-sm font-bold text-foreground">
                {wpEditId() ? "编辑工作日历方案" : "创建工作日历方案"}
              </Text>
              <Input
                testID="input-wp-name"
                class="px-3 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
                placeholder="方案名称（例如：中国法定+大小周 / 医疗倒班）"
                value={wpName()}
                onChange={(e) => wpName.set(e.value)}
              />

              <View class="flex-row items-center gap-2">
                <Button
                  testID="btn-wp-mode-weekly"
                  class="px-3 py-1 rounded border border-border"
                  style={
                    wpMode() === "weekly"
                      ? { backgroundColor: pal().selectedRowBg }
                      : undefined
                  }
                  onPress={() => {
                    wpMode.set("weekly");
                    refreshWorkdayPreview();
                  }}
                >
                  <Text class="text-xs text-foreground">每周固定规律</Text>
                </Button>
                <Button
                  testID="btn-wp-mode-shift"
                  class="px-3 py-1 rounded border border-border"
                  style={
                    wpMode() === "shift_cycle"
                      ? { backgroundColor: pal().selectedRowBg }
                      : undefined
                  }
                  onPress={() => {
                    wpMode.set("shift_cycle");
                    refreshWorkdayPreview();
                  }}
                >
                  <Text class="text-xs text-foreground">轮班 / 大小周周期</Text>
                </Button>
              </View>

              <If
                when={wpMode() === "weekly"}
                else={
                  <View class="flex-col gap-2">
                    <View class="flex-row items-center gap-2">
                      <Input
                        class="w-36 px-2.5 py-1 rounded border border-border bg-background text-xs text-foreground"
                        placeholder="起始基准日 YYYY-MM-DD"
                        value={wpAnchor()}
                        onChange={(e) => {
                          wpAnchor.set(e.value);
                          refreshWorkdayPreview();
                        }}
                      />
                      <Input
                        class="flex-1 px-2.5 py-1 rounded border border-border bg-background text-xs text-foreground"
                        placeholder="班次串 W=班 O=休（如 WWWWOO）"
                        value={wpPattern()}
                        onChange={(e) => {
                          wpPattern.set(e.value);
                          refreshWorkdayPreview();
                        }}
                      />
                    </View>
                  </View>
                }
              >
                <View class="flex-row flex-wrap gap-1.5">
                  {WEEK_CHIPS.map((lbl, idx) => {
                    const active = () => wpWeekly().includes(idx);
                    return (
                      <Button
                        testID={`btn-wp-day-${idx}`}
                        class="px-2.5 py-1 rounded border border-border"
                        style={
                          active()
                            ? { backgroundColor: pal().selectedRowBg }
                            : undefined
                        }
                        onPress={() => {
                          wpWeekly.update((prev) =>
                            prev.includes(idx)
                              ? prev.filter((d) => d !== idx)
                              : [...prev, idx],
                          );
                          refreshWorkdayPreview();
                        }}
                      >
                        <Text class="text-xs text-foreground">{lbl}</Text>
                      </Button>
                    );
                  })}
                </View>
              </If>

              {/* ICS Rules Binding */}
              <If when={store.subscriptions().length > 0}>
                <Divider />
                <Text class="text-xs font-semibold text-muted-foreground">
                  关联 ICS 订阅角色
                </Text>
                <Each of={store.subscriptions()} key={(s) => s.id}>
                  {(sub) => {
                    const rule = () =>
                      wpIcsRules().find((r) => r.subscription_id === sub().id);
                    const upsert = (nextRule: WorkdayICSRule) => {
                      wpIcsRules.update((prev) => {
                        const rest = prev.filter(
                          (r) => r.subscription_id !== sub().id,
                        );
                        return nextRule.role ? [...rest, nextRule] : rest;
                      });
                      refreshWorkdayPreview();
                    };
                    return (
                      <View class="flex-col gap-1 p-2 rounded border border-border bg-background">
                        <View class="flex-row items-center justify-between gap-2">
                          <Text class="text-xs font-medium text-foreground">
                            {sub().title}
                          </Text>
                          <ThemedSelect
                            value={rule()?.role ?? ""}
                            items={[
                              { value: "", title: "不关联" },
                              { value: "keyword", title: "按关键词区分休与班" },
                              { value: "holiday", title: "全部视为休假日" },
                              { value: "workday", title: "全部视为补班工作日" },
                            ]}
                            onChange={(v) =>
                              upsert({
                                subscription_id: sub().id,
                                role: v ?? "",
                                workday_keywords: rule()?.workday_keywords,
                                holiday_keywords: rule()?.holiday_keywords,
                              })
                            }
                          />
                        </View>
                        <If when={rule()?.role === "keyword"}>
                          <Input
                            class="px-2 py-1 rounded border border-border bg-card text-[11px] text-foreground"
                            placeholder="补班关键词（逗号分隔，如：班,调休）"
                            value={(rule()?.workday_keywords ?? []).join(",")}
                            onChange={(e) =>
                              upsert({
                                subscription_id: sub().id,
                                role: "keyword",
                                workday_keywords: splitKeywordsCSV(e.value),
                                holiday_keywords: rule()?.holiday_keywords,
                              })
                            }
                          />
                        </If>
                      </View>
                    );
                  }}
                </Each>
              </If>

              {/* Extra holidays & workdays overrides */}
              <View class="flex-row items-center gap-2 flex-wrap">
                <Input
                  testID="input-wp-extra-holiday"
                  class="w-36 px-2.5 py-1 rounded border border-border bg-background text-xs text-foreground"
                  placeholder="休假 YYYY-MM-DD"
                  value={wpNewHoliday()}
                  onChange={(e) => wpNewHoliday.set(e.value)}
                />
                <SmallActionButton
                  testID="btn-wp-add-holiday"
                  label="+ 手动休假"
                  onPress={() => {
                    const d = wpNewHoliday().trim();
                    if (!d) return;
                    if (!wpExtraHolidays().includes(d)) {
                      wpExtraHolidays.update((p) => [...p, d]);
                      refreshWorkdayPreview();
                    }
                    wpNewHoliday.set("");
                  }}
                />
                <Input
                  class="w-36 px-2.5 py-1 rounded border border-border bg-background text-xs text-foreground"
                  placeholder="加班 YYYY-MM-DD"
                  value={wpNewWorkday()}
                  onChange={(e) => wpNewWorkday.set(e.value)}
                />
                <SmallActionButton
                  label="+ 手动上班"
                  onPress={() => {
                    const d = wpNewWorkday().trim();
                    if (!d) return;
                    if (!wpExtraWorkdays().includes(d)) {
                      wpExtraWorkdays.update((p) => [...p, d]);
                      refreshWorkdayPreview();
                    }
                    wpNewWorkday.set("");
                  }}
                />
              </View>

              {/* 14-day Preview Strip */}
              <View
                testID="workday-preview-strip"
                class="flex-row flex-wrap gap-1.5 pt-1"
              >
                <Each of={wpPreviewDays()} key={(d) => d.date}>
                  {(day) => (
                    <View
                      class="px-2 py-1 rounded border"
                      style={{
                        borderColor: day().is_workday
                          ? JEWEL.blue
                          : JEWEL.coral,
                        backgroundColor: day().is_workday
                          ? pal().pillBg
                          : pal().eventCardBg,
                      }}
                    >
                      <Text class="text-[10px] font-medium text-foreground">
                        {`${day().date.slice(5)} ${day().is_workday ? "班" : "休"}`}
                      </Text>
                      <Text class="text-[9px] text-muted-foreground">
                        {day().reason}
                      </Text>
                    </View>
                  )}
                </Each>
              </View>

              <View class="flex-row items-center justify-between gap-2 pt-1">
                <ThemedSwitch
                  checked={wpDefault()}
                  label="设为默认工作日历"
                  onChange={(on) => wpDefault.set(on)}
                />
                <View class="flex-row items-center gap-2">
                  <SmallActionButton label="重置" onPress={resetWorkdayEditor} />
                  <SmallActionButton
                    testID="btn-save-workday-profile"
                    label="保存工作日历方案"
                    variant="primary"
                    onPress={() => store.saveWorkdayProfile(buildDraftProfile())}
                  />
                </View>
              </View>
            </View>
          </View>
        </If>
      </Scroll>
    </View>
  );
}
