// The name of a model in a line of text.
import * as React from "react";

import { shortModel } from "../format";
import "../styles/menu.css";

/** ModelName shows the last part of a path. The whole name is there on hover and is read out. */
export function ModelName({ name }: { readonly name: string }): React.ReactElement {
  const short = shortModel(name);
  return (
    <span className="model-name" title={name}>
      {short === name ? (
        name
      ) : (
        <>
          <span aria-hidden="true">{short}</span>
          <span className="sr-only">{name}</span>
        </>
      )}
    </span>
  );
}
