// The model that a server offers instead of the saved one.
import test from "node:test";
import assert from "node:assert/strict";

import { createLiveState, readTurnEnd, reduceLive } from "../src/live.ts";
import { readUseModel, saveUseModel } from "../src/useModel.ts";

const USE = { entry: "main", model: "org/model-large" };

function server(saved: string): { calls: unknown[]; client: Parameters<typeof saveUseModel>[0] } {
  const calls: unknown[] = [];
  return {
    calls,
    client: {
      updateModel: async (name, patch) => void calls.push([name, patch]),
      getModels: async () => ({ roles: { main: "main", fast: "" }, models: [{ name: "main", model: saved, endpoint: "http://127.0.0.1:1/v1", remote: false, key_set: false, roles: ["main"] }] }),
    },
  };
}

test("only a complete offer is read", () => {
  assert.deepEqual(readUseModel({ ...USE, wrong: "model-large" }), USE);
  for (const value of [undefined, null, "x", {}, { entry: "main" }, { entry: "", model: "a" }, { entry: "main", model: 1 }]) {
    assert.equal(readUseModel(value), null);
  }
  assert.deepEqual(readTurnEnd({ status: "failed", exit_code: 1, use_model: USE }).useModel, USE);
  assert.equal(readTurnEnd({ status: "failed", exit_code: 1 }).useModel, null);
});

test("the end of the turn brings the offer", () => {
  const live = reduceLive(createLiveState(), { id: "1", type: "turn_ended", data: { status: "failed", exit_code: 1, reason: "x", use_model: USE } });
  assert.deepEqual(live.outcome?.useModel, USE);
});

test("saving sends only the full id, and the list is read again", async () => {
  const { calls, client } = server(USE.model);
  const fresh = await saveUseModel(client, USE);
  assert.deepEqual(calls, [["main", { model: USE.model }]]);
  assert.equal(fresh.models[0]?.model, USE.model);
});

test("a save that does not count is an error, so nothing is sent again", async () => {
  await assert.rejects(saveUseModel(server("model-large").client, USE), /another setting still names the old one/);
  await assert.rejects(saveUseModel({}, USE), /does not expose model edits/);
});
