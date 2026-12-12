import { expect, open, test } from "nsh/test";

interface LaunchOpts {
  seedConflict?: boolean;
  nowIso?: string;
}

async function openDesktop(extra?: LaunchOpts) {
  const app = await open("./App.tsx", {
    platform: "macos",
    width: 1280,
    height: 820,
    storage: {
      "astraia.launch": JSON.stringify({
        dbPath: ":memory:",
        nowIso: extra?.nowIso ?? "2026-12-14T10:00:00Z",
        fastArgon2: true,
        seedConflict: extra?.seedConflict ?? false,
      }),
    },
  });
  await app.waitFor("id:app-shell");
  expect(app.shows("id:desktop-shell")).toBe(true);
  return app;
}

test("desktop tasks: NLP quick-add, IME composition, subtasks hard-lock, and Markdown notes", async () => {
  const app = await openDesktop();

  // 1. IME composition preview
  await app.compose("id:input-quick-add", "zhoubao");
  expect(app.shows("id:ime-composing-badge")).toBe(true);
  expect(app.texts().join("\n")).toContain("zhoubao");
  await app.compose("id:input-quick-add", "");
  expect(app.shows("id:ime-composing-badge")).toBe(false);

  // 2. NLP quick-add parsing + auto-created tag
  await app.type("id:input-quick-add", "明天 14:30 提交周报 !高 #工作");
  expect(app.shows("id:nlp-preview-strip")).toBe(true);
  const nlpTexts = app.texts().join("\n");
  expect(nlpTexts).toContain("日期 2026-12-15 14:30");
  expect(nlpTexts).toContain("P3 高");
  expect(nlpTexts).toContain("#工作");

  await app.press("id:btn-quick-add-submit");
  await app.press("id:nav-all");
  const allTexts = app.texts().join("\n");
  expect(allTexts).toContain("提交周报");
  expect(allTexts).toContain("#工作");

  // 3. Inline Markdown notes (RichEditor <-> raw toggle & save)
  await app.press("label:展开 提交周报");
  expect(app.shows("text:保存备注")).toBe(true);
  await app.press("text:源码");
  await app.type(
    "text:编写 Markdown 备注（支持 - [ ] 任务清单与代码块）…",
    "- [ ] 核对数据",
  );
  await app.press("text:即时渲染");
  await app.press("text:保存备注");
  expect(app.texts()).toContain("已保存备注");

  // 4. Sequential subtasks + hard-lock enforcement + unlock flow
  await app.type("text:添加子任务…", "步骤一");
  await app.press("text:+ 添加");
  await app.type("text:添加子任务…", "步骤二");
  await app.press("text:+ 添加");

  await app.press("text:按顺序执行");
  expect(app.shows("label:锁定子任务 步骤二")).toBe(true);

  await app.press("label:锁定子任务 步骤二");
  expect(app.shows("id:toast-stack")).toBe(true);
  const lockToast = app.texts().join("\n");
  expect(lockToast).toContain("步骤一");
  expect(lockToast).toContain("前往前置");
  if (app.shows("id:toast-close-0")) {
    await app.press("id:toast-close-0");
  }

  await app.press("label:切换子任务 步骤一");
  expect(app.shows("label:锁定子任务 步骤二")).toBe(false);
  expect(app.shows("label:切换子任务 步骤二")).toBe(true);

  await app.press("label:切换子任务 步骤二");
  expect(app.texts()).toContain("2/2");
});

test("desktop My Day suggestions, workday recurrence preview/spawn, reorder, and delete Undo", async () => {
  const app = await openDesktop();

  // Create overdue task & undated backlog task in Inbox
  await app.press("id:nav-inbox");
  await app.type("id:input-quick-add", "报销单");
  await app.type("id:input-quick-due", "2026-12-10");
  await app.press("id:btn-quick-add-submit");

  await app.type("id:input-quick-add", "整理桌面");
  await app.press("id:btn-quick-add-submit");

  // Open My Day & Suggestions drawer
  await app.press("id:nav-today");
  await app.press("id:btn-toggle-suggestions");
  expect(app.shows("id:today-suggestions-drawer")).toBe(true);
  const suggTexts = app.texts().join("\n");
  expect(suggTexts).toContain("报销单");
  expect(suggTexts).toContain("整理桌面");

  // Add overdue task to Today while preserving due_date
  await app.press("id:btn-add-all-overdue-today");
  const afterSuggTexts = app.texts().join("\n");
  expect(afterSuggTexts).toContain("报销单");
  expect(afterSuggTexts).toContain("已逾期 · 2026-12-10");

  // Create second Today task and test fractional-indexing reorder
  await app.type("id:input-quick-add", "站会准备");
  await app.press("id:btn-quick-add-submit");

  const y1 = app.layout("label:选中任务 报销单")!.y;
  const y2 = app.layout("label:选中任务 站会准备")!.y;
  if (y1 < y2) {
    await app.press("label:下移 报销单");
    expect(app.layout("label:选中任务 报销单")!.y).toBeGreaterThan(
      app.layout("label:选中任务 站会准备")!.y,
    );
  } else {
    await app.press("label:下移 站会准备");
    expect(app.layout("label:选中任务 站会准备")!.y).toBeGreaterThan(
      app.layout("label:选中任务 报销单")!.y,
    );
  }

  // Configure Workday recurrence on 站会准备 starting Friday 2026-12-18 (skips Sat/Sun 19-20)
  await app.press("label:选中任务 站会准备");
  await app.clear("id:input-inspector-due-date");
  await app.type("id:input-inspector-due-date", "2026-12-18");
  await app.press("id:btn-inspector-save-task");

  await app.press("id:select-rec-cadence");
  await app.press("text:每个工作日");
  expect(app.shows("id:rec-preview-list")).toBe(true);
  const previewTexts = app.texts().join("\n");
  expect(previewTexts).toContain("2026-12-18");
  expect(previewTexts).toContain("2026-12-21");
  expect(previewTexts).not.toContain("2026-12-19");
  expect(previewTexts).not.toContain("2026-12-20");

  await app.press("id:btn-rec-apply");
  await app.press("id:btn-inspector-today-toggle");
  expect(app.texts()).toContain("↻ 周期");

  await app.press("label:完成 站会准备");
  expect(app.texts().join("\n")).toContain("已生成下期任务 (2026-12-21)");

  // Delete 报销单 -> Undo restores it
  await app.press("label:删除 报销单");
  expect(app.shows("id:toast-action-0")).toBe(true);
  await app.press("id:toast-action-0");
  expect(app.texts()).toContain("报销单");
});

test("desktop calendar: month/week/day views, recurring event exception, PanResponder drag/move/resize, and ICS sample", async () => {
  const app = await openDesktop();

  // Create backlog task so dock shows cal-pool-task-0
  await app.press("id:nav-inbox");
  await app.type("id:input-quick-add", "深度写代码");
  await app.press("id:btn-quick-add-submit");

  // Switch to Calendar and cycle Month -> Day views
  await app.press("id:nav-calendar");
  await app.press("id:btn-cal-mode-month");
  expect(app.shows("id:calendar-month-grid")).toBe(true);
  expect(app.shows("id:month-cell-2026-12-14")).toBe(true);

  await app.press("id:btn-cal-mode-day");
  expect(app.shows("id:day-col-2026-12-14")).toBe(true);

  // Create recurring event via modal
  await app.press("id:btn-cal-new-event");
  expect(app.shows("id:dialog-new-event")).toBe(true);
  await app.type("id:input-new-event-title", "架构评审");
  await app.clear("id:input-new-event-start");
  await app.type("id:input-new-event-start", "11:00");
  await app.clear("id:input-new-event-end");
  await app.type("id:input-new-event-end", "12:00");
  await app.type("id:input-new-event-rrule", "FREQ=WEEKLY;BYDAY=MO");
  await app.press("id:btn-confirm-new-event");
  expect(app.shows("label:日程 架构评审")).toBe(true);

  // Event Inspector: exclude occurrence + Undo, then split single exception
  await app.press("label:日程 架构评审");
  await app.press("id:btn-event-exclude-current");
  expect(app.texts().join("\n")).toContain("已排除 1 个期次");
  expect(app.shows("label:日程 架构评审")).toBe(false);

  await app.press("id:toast-action-0");
  expect(app.shows("label:日程 架构评审")).toBe(true);

  await app.press("id:btn-event-create-exception");
  expect(app.texts().join("\n")).toContain("单期例外实例");

  // PanResponder drag-and-hold from dock onto Day column (visible viewport y = 340)
  const pool = app.layout("id:cal-pool-task-0")!;
  const col = app.layout("id:day-col-2026-12-14")!;
  const targetX = col.x + col.width / 2;
  const targetY = 340;
  const dx = targetX - (pool.x + pool.width / 2);
  const dy = targetY - (pool.y + pool.height / 2);

  await app.dragAndHold("id:cal-pool-task-0", { x: dx, y: dy });
  expect(app.shows("id:timeline-drag-preview")).toBe(true);
  await app.drop();
  expect(app.shows("label:时间块 深度写代码")).toBe(true);

  // Drag Time-Block body down by 56pt (+1h) and resize grip down by 28pt (+30m)
  const beforeMove = app.layout("label:时间块 深度写代码")!;
  await app.drag("label:时间块 深度写代码", { y: 56 });
  const afterMove = app.layout("label:时间块 深度写代码")!;
  expect(afterMove.y).toBeGreaterThan(beforeMove.y + 40);

  await app.drag("label:缩放 深度写代码", { y: 28 });
  const afterResize = app.layout("label:时间块 深度写代码")!;
  expect(afterResize.height).toBeGreaterThan(afterMove.height + 10);
  expect(app.texts().join("\n")).toMatch(/2026-12-14 03:00–?0?4:(15|30)|2026-12-14 03:00-04:(15|30)/);

  // Seed sample ICS & toggle sub_events layer in Week view
  await app.press("id:nav-settings");
  await app.press("id:settings-tab-2");
  await app.press("id:btn-seed-sample-ics");
  await app.press("id:nav-calendar");
  await app.press("id:btn-cal-mode-week");
  expect(app.texts().join("\n")).toContain("NBA 焦点战：湖人 vs 勇士");

  await app.press("id:toggle-layer-subevents");
  expect(app.texts().join("\n")).not.toContain("NBA 焦点战：湖人 vs 勇士");
  await app.press("id:toggle-layer-subevents");
  expect(app.texts().join("\n")).toContain("NBA 焦点战：湖人 vs 勇士");
});

test("desktop settings 5 tabs: theme switch, async E2EE vault create + recovery unlock, conflict DiffView merge, and workday profile CRUD", async () => {
  const app = await openDesktop({ seedConflict: true });

  await app.keyboard.press("mod+,");
  expect(app.shows("id:settings-view")).toBe(true);

  // Tab 0: Theme toggle
  await app.press("id:btn-theme-dark");
  await app.press("id:btn-theme-light");
  expect(app.shows("id:btn-theme-light")).toBe(true);

  // Tab 1: Async Vault creation + Recovery Key unlock
  await app.press("id:settings-tab-1");
  await app.type("id:input-vault-password", "SuperSecret#2026");
  await app.press("id:btn-create-vault");
  await app.waitFor("id:recovery-key-card", { timeout: 10000 });

  const recoveryKey = app
    .texts()
    .find((t) => /^[0-9A-Z]{4}(-[0-9A-Z]{4})+$/i.test(t.trim()));
  expect(recoveryKey).toBeDefined();

  await app.type("id:input-recovery-key", recoveryKey!);
  await app.press("id:btn-unlock-recovery");
  await app.waitUntil(() => app.texts().join("\n").includes("已通过恢复密钥解锁"), {
    timeout: 10000,
  });

  // Tab 3: Seeded long-notes conflict DiffView + layout toggle + append merge
  await app.press("id:settings-tab-3");
  expect(app.shows("id:btn-diff-layout-toggle")).toBe(true);
  await app.press("id:btn-diff-layout-toggle");
  expect(app.texts().join("\n")).toContain("unified");

  await app.press("text:追加合并两者");
  expect(app.shows("id:conflicts-empty-state")).toBe(true);

  // Tab 4: Workday Profile CRUD & 14-day preview strip
  await app.press("id:settings-tab-4");
  await app.type("id:input-wp-name", "研发大小周");
  await app.press("id:btn-wp-mode-shift");
  await app.type("id:input-wp-extra-holiday", "2026-12-16");
  await app.press("id:btn-wp-add-holiday");
  expect(app.shows("id:workday-preview-strip")).toBe(true);
  expect(app.texts()).toContain("12-16 休");

  await app.press("id:btn-save-workday-profile");
  expect(app.texts()).toContain("研发大小周");
});

test("command palette shortcuts & compact mobile adaptive shell (iOS 390x844)", async () => {
  // Part A: Desktop keyboard shortcuts
  const desktop = await openDesktop();
  await desktop.keyboard.press("mod+k");
  expect(desktop.shows("id:command-palette")).toBe(true);
  await desktop.press("text:前往：日程与时间块");
  expect(desktop.shows("id:calendar-view")).toBe(true);

  expect(desktop.shows("id:inspector-pane")).toBe(true);
  await desktop.keyboard.press("mod+\\");
  expect(desktop.shows("id:inspector-pane")).toBe(false);
  await desktop.keyboard.press("mod+\\");
  expect(desktop.shows("id:inspector-pane")).toBe(true);

  // Part B: Compact mobile (iPhone 390x844)
  const mobile = await open("./App.tsx", {
    platform: "ios",
    width: 390,
    height: 844,
    storage: {
      "astraia.launch": JSON.stringify({
        dbPath: ":memory:",
        nowIso: "2026-12-14T10:00:00Z",
        fastArgon2: true,
      }),
    },
  });
  await mobile.waitFor("id:app-shell");
  expect(mobile.shows("id:mobile-shell")).toBe(true);
  expect(mobile.shows("id:mobile-tabbar")).toBe(true);
  expect(mobile.shows("id:desktop-shell")).toBe(false);

  // Add task and tap to open bottom Inspector Sheet
  await mobile.type("id:input-quick-add", "移动端验证");
  await mobile.press("id:btn-quick-add-submit");
  await mobile.press("label:选中任务 移动端验证");
  expect(mobile.shows("id:inspector-pane")).toBe(true);
  await mobile.press("text:关闭");

  // Open left Drawer Sheet
  await mobile.press("id:btn-mobile-drawer");
  expect(mobile.shows("id:btn-close-drawer")).toBe(true);
  await mobile.press("id:btn-close-drawer");

  // Switch bottom tabs
  await mobile.press("id:mobile-tab-calendar");
  expect(mobile.shows("id:calendar-view")).toBe(true);
  await mobile.press("id:mobile-tab-settings");
  expect(mobile.shows("id:settings-view")).toBe(true);
  await mobile.press("id:mobile-tab-today");
  expect(mobile.shows("id:tasks-nav-title")).toBe(true);
});
