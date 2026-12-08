import * as React from "react";
import { jsonRows } from "../transcript";
import { CollapsibleText } from "./CollapsibleText";

/**
 * ToolResult shows an MCP tool's result: a table when the result is JSON rows
 * (an array of objects, or an object holding one), otherwise the shared
 * collapsible text block.
 */
export function ToolResult({
  text,
  bodyClassName,
}: {
  readonly text: string;
  readonly bodyClassName?: string;
}): React.ReactElement {
  const safeText = typeof text === "string" ? text : "";
  const table = jsonRows(safeText);
  if (table === null) {
    return <CollapsibleText text={safeText} label="result" maxLines={40} copy {...(bodyClassName !== undefined ? { bodyClassName } : {})} />;
  }
  return (
    <div className="tool-table">
      <table className="tool-table__table">
        <thead>
          <tr>
            {table.columns.map((column) => (
              <th key={column} scope="col">
                {column}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {table.rows.map((row, index) => (
            <tr key={index}>
              {row.map((cell, cellIndex) => (
                <td key={cellIndex} title={cell}>
                  {cell}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      {table.hidden > 0 ? <p className="muted tool-table__more">{table.hidden} more rows not shown</p> : null}
    </div>
  );
}
