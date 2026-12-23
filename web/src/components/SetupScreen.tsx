// The first-run setup: shown instead of the chat while no config file exists.
// SetupScreen talks to the server; SetupView renders one state and is what the
// render tests cover.
import * as React from "react";

import type { WebClient } from "../api";
import { BrandMark } from "../brand";
import { IconRefresh } from "../icons";
import { addModelProblem } from "../settings";
import { INITIAL_SETUP, canSaveChoice, foundServers, readSetupServers, readSetupTest, setupReducer } from "../setup";
import type { SetupAction, SetupChoice, SetupServer, SetupState, SetupTest } from "../setup";
import "../styles/setup.css";

export interface ManualModel {
  readonly name: string;
  readonly model: string;
  readonly endpoint: string;
}

export interface SetupViewProps {
  readonly state: SetupState;
  readonly onLook: () => void;
  readonly onChoose: (choice: SetupChoice) => void;
  readonly onTest: () => void;
  readonly onSave: () => void;
  readonly onSaveManual: (model: ManualModel) => void;
  readonly onSkip: () => void;
}

function errorText(error: unknown): string {
  return error instanceof Error && error.message.length > 0 ? error.message : "The request failed.";
}

function testText(test: SetupTest): string {
  switch (test.phase) {
    case "idle":
      return "";
    case "running":
      return "Waiting for the model to answer. The first answer can take a minute while the model loads.";
    case "ok":
      return test.latencyMs === null ? "The model answered." : `The model answered in ${(test.latencyMs / 1000).toFixed(1)} s.`;
    case "failed":
      return test.message;
  }
}

function ServerModels({
  server,
  choice,
  disabled,
  onChoose,
}: {
  readonly server: SetupServer;
  readonly choice: SetupChoice | null;
  readonly disabled: boolean;
  readonly onChoose: (choice: SetupChoice) => void;
}): React.ReactElement {
  return (
    <fieldset className="setup__server" disabled={disabled}>
      <legend>
        {server.name} <span className="muted">port {server.port}</span>
      </legend>
      {server.models.length === 0 ? (
        <p className="muted">This server is running but lists no models. Add or load a model there, then look again.</p>
      ) : (
        server.models.map((model) => (
          <label key={model} className="setup__model">
            <input
              type="radio"
              name="setup-model"
              value={`${server.id} ${model}`}
              checked={choice !== null && choice.server === server.id && choice.model === model}
              onChange={() => onChoose({ server: server.id, model })}
            />
            <span>{model}</span>
          </label>
        ))
      )}
    </fieldset>
  );
}

function ManualForm({
  saving,
  onSave,
}: {
  readonly saving: boolean;
  readonly onSave: (model: ManualModel) => void;
}): React.ReactElement {
  const [draft, setDraft] = React.useState<ManualModel>({ name: "local", model: "", endpoint: "" });
  const problem = addModelProblem(draft);
  const field = (key: keyof ManualModel, label: string, placeholder: string): React.ReactElement => (
    <label className="field">
      <span>{label}</span>
      <input
        type="text"
        value={draft[key]}
        placeholder={placeholder}
        autoComplete="off"
        spellCheck={false}
        onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
          const value = event.target.value;
          setDraft((previous) => ({ ...previous, [key]: value }));
        }}
      />
    </label>
  );
  return (
    <form
      className="setup__manual-form"
      onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (problem === null && !saving) {
          onSave({ name: draft.name.trim(), model: draft.model.trim(), endpoint: draft.endpoint.trim() });
        }
      }}
    >
      {field("endpoint", "Endpoint", "http://localhost:8000/v1")}
      {field("model", "Model id", "the id the server lists")}
      {field("name", "Name in Konsolai", "local")}
      <p className="muted">
        This entry is saved without a test. For an address outside this machine and your private network, Konsolai asks for
        your permission before it sends the first message.
      </p>
      <button type="submit" className="button button--outline" disabled={problem !== null || saving}>
        Save and open chat
      </button>
    </form>
  );
}

export function SetupView(props: SetupViewProps): React.ReactElement {
  const { state } = props;
  const { detection, choice, test, saving, saveError } = state;
  const found = foundServers(detection);
  const missing = detection.phase === "done" && found.length === 0;
  const pickable = found.some((server) => server.models.length > 0);
  const testing = test.phase === "running";
  return (
    <main className="setup" aria-labelledby="setup-title">
      <div className="setup__panel">
        <span className="brand-mark" aria-hidden="true">
          <BrandMark size={30} />
        </span>
        <h1 id="setup-title">Connect a model</h1>
        <p className="muted">Konsolai has no configuration yet. Pick a model server running on this machine to start.</p>

        <div role="status" className="setup__status">
          {detection.phase === "looking" ? <p>Looking for model servers on this machine…</p> : null}
          {missing ? <p>No model server found. Start one of these, then look again.</p> : null}
        </div>
        {detection.phase === "failed" ? (
          <p role="alert" className="setup__error">
            Could not look for model servers: {detection.message}
          </p>
        ) : null}

        {missing && detection.phase === "done" ? (
          <dl className="setup__commands">
            {detection.servers.map((server) => (
              <div key={server.id}>
                <dt>
                  {server.name} <span className="muted">port {server.port}</span>
                </dt>
                <dd>
                  <code>{server.startCommand}</code>
                </dd>
              </div>
            ))}
          </dl>
        ) : null}

        {found.map((server) => (
          <ServerModels key={server.id} server={server} choice={choice} disabled={saving} onChoose={props.onChoose} />
        ))}

        <div role="status" className={test.phase === "failed" ? "setup__status setup__error" : "setup__status"}>
          {test.phase === "idle" ? null : <p>{testText(test)}</p>}
        </div>
        {saveError !== null ? (
          <p role="alert" className="setup__error">
            Could not save: {saveError}
          </p>
        ) : null}

        <div className="setup__actions">
          {/* aria-disabled, not disabled, while a request runs: the button keeps the keyboard focus. */}
          {pickable ? (
            <>
              <button
                type="button"
                className="button button--outline"
                disabled={choice === null || saving}
                aria-disabled={testing}
                onClick={() => {
                  if (!testing) {
                    props.onTest();
                  }
                }}
              >
                {testing ? "Testing…" : "Test model"}
              </button>
              <button type="button" className="button button--primary" disabled={!canSaveChoice(state)} onClick={props.onSave}>
                {saving ? "Saving…" : "Save and open chat"}
              </button>
            </>
          ) : null}
          <button
            type="button"
            className={missing || detection.phase === "failed" ? "button button--primary" : "button button--outline"}
            disabled={saving}
            aria-disabled={detection.phase === "looking"}
            onClick={() => {
              if (detection.phase !== "looking") {
                props.onLook();
              }
            }}
          >
            <IconRefresh /> Retry
          </button>
          <button type="button" className="button button--outline" disabled={saving} onClick={props.onSkip}>
            Skip
          </button>
        </div>

        {detection.phase === "looking" ? null : (
          <details className="setup__manual" open={!pickable}>
            <summary>Enter a server by hand</summary>
            <ManualForm saving={saving} onSave={props.onSaveManual} />
          </details>
        )}
      </div>
    </main>
  );
}

export interface SetupScreenProps {
  readonly client: WebClient;
  /** The config file is written and the model is live. */
  readonly onSaved: () => void;
  readonly onSkip: () => void;
}

export function SetupScreen({ client, onSaved, onSkip }: SetupScreenProps): React.ReactElement {
  const [state, setState] = React.useState<SetupState>(INITIAL_SETUP);
  const [round, setRound] = React.useState(0);
  const dispatch = React.useCallback((action: SetupAction): void => {
    setState((previous) => setupReducer(previous, action));
  }, []);

  React.useEffect(() => {
    let cancelled = false;
    const look = async (): Promise<void> => {
      try {
        const raw = client.setupServers === undefined ? null : await client.setupServers();
        if (!cancelled) {
          dispatch({ type: "found", servers: readSetupServers(raw) });
        }
      } catch (error) {
        if (!cancelled) {
          dispatch({ type: "lookFailed", message: errorText(error) });
        }
      }
    };
    dispatch({ type: "look" });
    void look();
    return () => {
      cancelled = true;
    };
  }, [client, round, dispatch]);

  const runTest = async (choice: SetupChoice): Promise<void> => {
    dispatch({ type: "test" });
    let result: SetupTest;
    try {
      result = readSetupTest(await client.testSetupModel?.(choice));
    } catch (error) {
      result = { phase: "failed", message: errorText(error) };
    }
    dispatch({ type: "tested", choice, result });
  };

  const save = async (model: ManualModel): Promise<void> => {
    dispatch({ type: "save" });
    try {
      if (client.addModel === undefined) {
        throw new Error("This server cannot save a model.");
      }
      await client.addModel({ ...model, setup: true });
      onSaved();
    } catch (error) {
      dispatch({ type: "saveFailed", message: errorText(error) });
    }
  };

  const { choice } = state;
  const chosen = choice === null ? undefined : foundServers(state.detection).find((server) => server.id === choice.server);
  return (
    <SetupView
      state={state}
      onLook={() => setRound((value) => value + 1)}
      onChoose={(next) => dispatch({ type: "choose", choice: next })}
      onTest={() => {
        if (choice !== null) {
          void runTest(choice);
        }
      }}
      onSave={() => {
        if (choice !== null && chosen !== undefined) {
          void save({ name: chosen.id, model: choice.model, endpoint: chosen.endpoint });
        }
      }}
      onSaveManual={(model) => void save(model)}
      onSkip={onSkip}
    />
  );
}
