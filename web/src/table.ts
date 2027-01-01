// A table in a text file, as rows and cells.

export const MOST_ROWS = 500;

/** tableMark is what stands between two cells of this file, or null: it is no table. */
export function tableMark(path: string): "," | "\t" | null {
  return /\.csv$/i.test(path) ? "," : /\.tsv$/i.test(path) ? "\t" : null;
}

/** readTable reads cells, also quoted ones with a comma or a new line in them. Some files use ";". */
export function readTable(text: string, mark: "," | "\t"): readonly (readonly string[])[] {
  const first = text.slice(0, text.search(/\r?\n|$/));
  const between = mark === "," && !first.includes(",") && first.includes(";") ? ";" : mark;
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = "";
  let quoted = false;
  const endRow = (): void => {
    row.push(cell);
    if (row.length > 1 || cell.length > 0) {
      rows.push(row);
    }
    row = [];
    cell = "";
  };
  for (let index = 0; index < text.length && rows.length < MOST_ROWS; index += 1) {
    const sign = text.charAt(index);
    if (quoted) {
      if (sign !== '"') {
        cell += sign;
      } else if (text.charAt(index + 1) === '"') {
        cell += '"';
        index += 1;
      } else {
        quoted = false;
      }
    } else if (sign === '"' && cell.length === 0) {
      quoted = true;
    } else if (sign === between) {
      row.push(cell);
      cell = "";
    } else if (sign === "\n") {
      endRow();
    } else if (sign !== "\r") {
      cell += sign;
    }
  }
  if (rows.length < MOST_ROWS) {
    endRow();
  }
  return rows;
}
