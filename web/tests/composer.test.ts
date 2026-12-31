// The words of the message box.
import test from "node:test";
import assert from "node:assert/strict";

import {
  OTHER_FOLDER,
  agentModels,
  boxModel,
  contextPercent,
  entersText,
  entryKey,
  flowChoices,
  folderChoices,
  goneBlock,
  modelChoices,
  modelKey,
  noSandboxLine,
  placeholderFor,
} from "../src/composer.ts";
import type { ModelInfo } from "../src/types.ts";

function model(name: string, more: Partial<ModelInfo> = {}): ModelInfo {
  return { name, model: `${name}-model`, remote: false, status: "up", ...more };
}

test("no sandbox: one line for the machine, a true one for a container, none while it works", () => {
  const asks = "Unless you skip the questions, nothing changes without your yes, to the plan or to the command. Commands that only look may run without asking.";
  assert.equal(noSandboxLine("no sandbox"), `No sandbox. Commands run on your machine. ${asks}`);
  assert.equal(noSandboxLine("no sandbox", "bubblewrap is not installed"), `No sandbox: bubblewrap is not installed. Commands run on your machine. ${asks}`);
  const container = noSandboxLine("container, no inner sandbox");
  assert.equal(container, `No sandbox inside this container. Commands reach everything in it. ${asks}`);
  assert.doesNotMatch(container, /your machine/);
  assert.equal(noSandboxLine(""), "");
  assert.equal(noSandboxLine("  "), "");
});

test("the context is a whole percent, and nothing when it is not known", () => {
  assert.equal(contextPercent({ used: 7_800, window: 128_000 }), 6);
  assert.equal(contextPercent({ used: 200_000, window: 128_000 }), 100);
  assert.equal(contextPercent({ used: 10, window: 0 }), null);
  assert.equal(contextPercent({ used: Number.NaN, window: 10 }), null);
  assert.equal(contextPercent(null), null);
  assert.equal(contextPercent(undefined), null);
});

test("the placeholder says what the box can do now", () => {
  assert.equal(placeholderFor({ home: true, active: false, disabled: false }), "Describe it, or paste a screenshot");
  assert.equal(placeholderFor({ home: true, chat: true, active: false, disabled: false }), "Ask anything. No folder needed.");
  assert.equal(placeholderFor({ home: false, active: false, disabled: false }), "Ask a follow-up");
  assert.equal(placeholderFor({ home: false, active: true, disabled: false }), "Add something for the next step");
  // A turn runs and the box cannot send: it does not promise the next step.
  assert.equal(placeholderFor({ home: false, active: true, disabled: true }), "You can write again when this turn ends");
  assert.equal(placeholderFor({ home: false, active: false, disabled: true }), "You cannot write here now");
});

test("the flow menu: Auto and Try first need the sandbox; a skipped plan waits for nobody", () => {
  assert.deepEqual(
    flowChoices(false, false).map((choice) => [choice.name, choice.note, choice.disabled ?? false]),
    [
      ["Auto", "Starts at once. Shows a plan first when the job is big or unclear.", false],
      ["Try first", "Never stops for a plan. Asks once, at the end.", false],
      ["Plan first", "Always shows the plan before it changes a file.", false],
    ],
  );
  const [auto, tryFirst, planFirst] = flowChoices(true, false);
  for (const choice of [auto, tryFirst]) {
    assert.equal(choice?.disabled, true);
    assert.match(choice?.note ?? "", /^Needs the sandbox/);
  }
  assert.equal(planFirst?.disabled ?? false, false);
  assert.match(flowChoices(false, true)[2]?.note ?? "", /does not wait for your yes/);
});

test("the model menu: where a model runs, and its state only when it is not up", () => {
  const choices = modelChoices([
    model("a"),
    model("b", { status: "online", remote: true }),
    model("c", { status: "offline" }),
    model("d", { status: "checking", remote: true }),
    model("e", { status: "unknown" }),
  ]);
  assert.deepEqual(choices.map((choice) => choice.note), [
    "On this machine.",
    "Remote.",
    "On this machine. Offline.",
    "Remote. Checking.",
    "On this machine. Status not known.",
  ]);
  assert.deepEqual(choices.map((choice) => choice.value), ["a", "b", "c", "d", "e"]);
  // One model with two entries in the config.
  assert.deepEqual(modelChoices([model("a", { model: "m" }), model("b", { model: "m" })]).map((choice) => choice.name), ["m (a)", "m (b)"]);
});

test("the model of the box is the saved one, and a missing one never becomes another", () => {
  // The main entry of the settings has no id, and another entry is named "main".
  const local = model("main", { entry: "local-qwen", model: "", served: "/models/Qwen3-27B.gguf" });
  const other = model("entry:main", { entry: "main", model: "big-one", remote: true });
  const rows = [local, other];
  assert.equal(modelKey(local), "entry:local-qwen");
  assert.deepEqual(modelChoices(rows).map((choice) => [choice.value, choice.name]), [
    ["entry:local-qwen", "Qwen3-27B.gguf"],
    ["entry:main", "big-one"],
  ]);
  assert.equal(boxModel(rows, null).model, local);
  assert.equal(boxModel(rows, entryKey("main")).model, other);
  // The roles changed: the session keeps its model.
  const swapped = [model("main", { entry: "main", model: "big-one", remote: true }), model("local-qwen", { entry: "local-qwen", model: "" })];
  assert.equal(boxModel(swapped, entryKey("local-qwen")).model?.entry, "local-qwen");
  // A server without entries still gets its label.
  assert.equal(modelKey(model("main")), "main");
  assert.equal(entryKey(undefined), null);

  const gone = boxModel(rows, entryKey("old"));
  assert.deepEqual(gone, { model: null, gone: "old" });
  assert.deepEqual(goneBlock(rows, gone.gone), {
    text: "old is not in the settings any more",
    use: { value: "entry:local-qwen", name: "Qwen3-27B.gguf" },
  });
  assert.equal(goneBlock(rows, ""), null);
  // Before the first list there is nothing to say.
  assert.deepEqual(boxModel([], entryKey("old")), { model: null, gone: "" });
});

test("a message to an agent goes to the model of the agent", () => {
  const rows = [model("main", { entry: "a", model: "one" }), model("b", { entry: "b", model: "two" })];
  assert.deepEqual(agentModels(rows, "b"), [rows[1]]);
  assert.deepEqual(agentModels(rows, "one"), [rows[0]]);
  assert.deepEqual(agentModels(rows, "none"), []);
});

test("the folder menu: the recent ones, the chosen one always, then another folder", () => {
  const recent = Array.from({ length: 12 }, (_, index) => ({ name: `p${index}`, path: `/work/p${index}` }));
  const none = folderChoices(null, recent);
  assert.deepEqual(none.map((choice) => choice.name), ["p0", "p1", "p2", "p3", "p4", "p5", "p6", "p7", "Open another folder"]);
  assert.equal(none.at(-1)?.value, OTHER_FOLDER);
  assert.equal(none[0]?.note, "/work/p0");
  assert.equal(folderChoices(null, recent, "/work")[0]?.note, "~/p0");
  const far = folderChoices({ name: "p11", path: "/work/p11" }, recent);
  assert.equal(far.length, 9);
  assert.equal(far[0]?.name, "p11");
  assert.deepEqual(folderChoices({ name: "p1", path: "/work/p1" }, recent), none);
  assert.deepEqual(folderChoices(null, []).map((choice) => choice.name), ["Open another folder"]);
});

test("Enter saves or sends, but not in the middle of a word", () => {
  const key = (name: string, more: { shiftKey?: boolean; isComposing?: boolean; keyCode?: number } = {}): boolean =>
    entersText({ key: name, shiftKey: more.shiftKey ?? false, nativeEvent: { isComposing: more.isComposing ?? false, keyCode: more.keyCode ?? 13 } });
  assert.equal(key("Enter"), true);
  assert.equal(key("Enter", { shiftKey: true }), false, "a new line");
  assert.equal(key("Enter", { isComposing: true }), false, "the end of a Japanese word");
  assert.equal(key("Enter", { keyCode: 229 }), false, "the same in Safari");
  assert.equal(key("a", { keyCode: 65 }), false);
});
