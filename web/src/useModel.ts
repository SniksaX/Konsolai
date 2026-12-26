import { reloadModels } from "./config.ts";
import type { ModelAdminClient } from "./config.ts";
import { isRecord } from "./read.ts";
import type { ConfigModelsResponse, UseModel } from "./types.ts";

/** readUseModel reads the one model that the server offered instead of the saved one. */
export function readUseModel(value: unknown): UseModel | null {
  if (!isRecord(value) || typeof value["entry"] !== "string" || typeof value["model"] !== "string") {
    return null;
  }
  const [entry, model] = [value["entry"], value["model"]];
  return entry.length > 0 && model.length > 0 ? { entry, model } : null;
}

/**
 * saveUseModel saves the full id for the model of the settings and returns the
 * fresh list. It fails when the settings still name another id afterwards, as
 * with one from the environment: the message would only fail again.
 */
export async function saveUseModel(client: ModelAdminClient, use: UseModel): Promise<ConfigModelsResponse> {
  if (client.updateModel === undefined) {
    throw new Error("This server does not expose model edits.");
  }
  await client.updateModel(use.entry, { model: use.model });
  const fresh = await reloadModels(client);
  if (fresh.models.find((model) => model.name === use.entry)?.model !== use.model) {
    throw new Error("The model was saved, but another setting still names the old one, for example an environment variable. The message was not sent again.");
  }
  return fresh;
}
