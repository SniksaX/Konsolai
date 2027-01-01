// The folder of a session in the header: its path from the home folder, and the
// whole path to read and to copy.
import * as React from "react";

import { copyText } from "../clipboard";
import { homePath, pathParts } from "../workspace";
import { useCopied } from "./CodeBlock";
import { MenuButton } from "./Menu";

const nothing = (): void => undefined;

export function FolderMenu({
  path,
  home,
  branch,
}: {
  readonly path: string;
  readonly home: string;
  /** null without git, undefined while it is not known. */
  readonly branch: string | null | undefined;
}): React.ReactElement {
  const [lead, last] = pathParts(homePath(path, home));
  return (
    <span className="topbar__folder">
      <MenuButton
        label="Folder"
        lead={lead}
        text={last}
        full={path}
        tail={branch === undefined ? "" : `/ ${branch ?? "no git"}`}
        value={null}
        choices={[]}
        onPick={nothing}
        align="right"
      >
        <PathEntry path={path} />
      </MenuButton>
    </span>
  );
}

/** PathEntry is what the menu holds: the whole path and the way to take it along. */
export function PathEntry({ path }: { readonly path: string }): React.ReactElement {
  const button = React.useRef<HTMLButtonElement>(null);
  const [state, copy] = useCopied(async () => {
    const done = await copyText(path);
    // Without the clipboard of the browser the copy takes the focus, and the keys of the menu with it.
    button.current?.focus();
    return done;
  });
  const said = state === "copied" ? "Copied" : state === "failed" ? "Copy failed" : "";
  return (
    <>
      <p className="menu__path">{path}</p>
      <button ref={button} type="button" role="menuitem" tabIndex={-1} className="menu__item menu__item--plain" onClick={copy}>
        <span className="menu__name">{said.length > 0 ? said : "Copy path"}</span>
      </button>
      <span className="sr-only" role="status">
        {said}
      </span>
    </>
  );
}
