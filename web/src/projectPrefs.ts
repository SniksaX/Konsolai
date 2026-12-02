// WEB-24 F4: project display preferences — label, hidden, order and one-level
// nesting. The folder is never renamed; these are display keys merged with the
// session-derived project groups.

import type { ProjectGroup, ProjectPref, ProjectPrefsResponse } from "./types.ts";
import { isRecord, readBool, readNumber, readTrimmed } from "./read.ts";

/** readProjectPref normalizes one preference row. */
export function readProjectPref(value: unknown): ProjectPref | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const path = readTrimmed(record["path"]);
  if (path.length === 0) {
    return null;
  }
  return {
    path,
    label: readTrimmed(record["label"]),
    hidden: readBool(record["hidden"]) === true,
    position: Math.max(0, Math.trunc(readNumber(record["position"]) ?? 0)),
    parent: readTrimmed(record["parent"]),
  };
}

/** readProjectPrefs normalizes GET /api/project-prefs (tolerant of a bare list). */
export function readProjectPrefs(value: unknown): ProjectPrefsResponse | null {
  const record = isRecord(value) ? value : null;
  const source = record !== null ? record["projects"] : value;
  if (!Array.isArray(source)) {
    return null;
  }
  const projects: ProjectPref[] = [];
  for (const raw of source) {
    const pref = readProjectPref(raw);
    if (pref !== null) {
      projects.push(pref);
    }
  }
  const profile = record !== null ? readTrimmed(record["profile"]) : "";
  return { profile: profile.length > 0 ? profile : "default", projects };
}

/** prefMap indexes preferences by path. */
export function prefMap(prefs: ProjectPrefsResponse | null): ReadonlyMap<string, ProjectPref> {
  const map = new Map<string, ProjectPref>();
  for (const pref of prefs?.projects ?? []) {
    map.set(pref.path, pref);
  }
  return map;
}

/** projectLabel returns the display label (prefs) or the folder name. */
export function projectLabel(project: ProjectGroup, prefs: ProjectPrefsResponse | null): string {
  const pref = prefMap(prefs).get(project.workspace ?? project.id);
  const label = pref?.label ?? project.label ?? "";
  return label.trim().length > 0 ? label.trim() : project.name;
}

/** isPathDescendant reports whether path is strictly below ancestor. */
export function isPathDescendant(path: string, ancestor: string): boolean {
  const cleanPath = path.replace(/\/+$/, "");
  const cleanAncestor = ancestor.replace(/\/+$/, "");
  return cleanPath !== cleanAncestor && cleanPath.startsWith(`${cleanAncestor}/`);
}

/** canNestProject enforces one level and refuses cycles/self-nesting. */
export function canNestProject(child: string, parent: string): boolean {
  if (child.length === 0 || parent.length === 0 || child === parent) {
    return false;
  }
  return !isPathDescendant(parent, child);
}

/**
 * applyProjectPrefs merges the session-derived groups with the display prefs:
 * labels/hidden replace the group's fields, top-level order comes from
 * position, and a nested group (parent pref) is placed directly after its
 * parent with depth 1. Hidden groups are filtered unless showHidden.
 */
export function applyProjectPrefs(
  projects: readonly ProjectGroup[],
  prefs: ProjectPrefsResponse | null,
  showHidden: boolean,
): readonly ProjectGroup[] {
  const map = prefMap(prefs);
  const keyOf = (project: ProjectGroup): string => project.workspace ?? project.id;
  const merged = projects.map((project) => {
    const pref = map.get(keyOf(project));
    return {
      ...project,
      ...(pref !== undefined && pref.label.length > 0 ? { label: pref.label } : {}),
      ...(pref !== undefined && pref.hidden ? { hidden: true } : {}),
    };
  });
  const rank = (project: ProjectGroup): number => map.get(keyOf(project))?.position ?? Number.MAX_SAFE_INTEGER;
  const parentOf = (project: ProjectGroup): string => map.get(keyOf(project))?.parent ?? "";
  const byPath = new Map(merged.map((project) => [keyOf(project), project]));
  const top = merged
    .filter((project) => {
      const parent = parentOf(project);
      return parent.length === 0 || !byPath.has(parent) || parent === keyOf(project);
    })
    .slice()
    .sort((a, b) => rank(a) - rank(b) || keyOf(a).localeCompare(keyOf(b)));
  const out: ProjectGroup[] = [];
  for (const project of top) {
    if (project.hidden === true && !showHidden) {
      continue;
    }
    out.push({ ...project, depth: 0 });
    const children = merged
      .filter((child) => parentOf(child) === keyOf(project) && keyOf(child) !== keyOf(project))
      .slice()
      .sort((a, b) => rank(a) - rank(b) || keyOf(a).localeCompare(keyOf(b)));
    for (const child of children) {
      if (child.hidden === true && !showHidden) {
        continue;
      }
      out.push({ ...child, depth: 1, hidden: child.hidden === true });
    }
  }
  return out;
}

/** topLevelOrder returns the draggable top-level path order (prefs order). */
export function topLevelOrder(projects: readonly ProjectGroup[], prefs: ProjectPrefsResponse | null): readonly string[] {
  const map = prefMap(prefs);
  const visible = applyProjectPrefs(projects, prefs, true).filter((project) => project.depth !== 1);
  return visible
    .slice()
    .sort(
      (a, b) =>
        (map.get(a.workspace ?? a.id)?.position ?? Number.MAX_SAFE_INTEGER) -
          (map.get(b.workspace ?? b.id)?.position ?? Number.MAX_SAFE_INTEGER) ||
        (a.workspace ?? a.id).localeCompare(b.workspace ?? b.id),
    )
    .map((project) => project.workspace ?? project.id);
}

/** reorderedPaths moves `from` before `to` (drag reorder of top-level rows). */
export function reorderedPaths(paths: readonly string[], from: string, to: string): readonly string[] {
  const next = paths.filter((path) => path !== from);
  if (from === to) {
    return paths;
  }
  const index = next.indexOf(to);
  if (index < 0) {
    return [...next, from];
  }
  return [...next.slice(0, index), from, ...next.slice(index)];
}

/** prefPatchForRename returns the upsert body for an inline project rename. */
export function prefPatchForRename(path: string, label: string): { readonly path: string; readonly label: string } {
  return { path, label: Array.from(label.trim()).slice(0, 80).join("") };
}

/** prefPatchForHidden returns the upsert body for hide/unhide. */
export function prefPatchForHidden(path: string, hidden: boolean): { readonly path: string; readonly hidden: boolean } {
  return { path, hidden };
}

/** prefPatchForParent returns the upsert body for (un)nesting one level. */
export function prefPatchForParent(path: string, parent: string): { readonly path: string; readonly parent: string | null } {
  return { path, parent: parent.length > 0 ? parent : null };
}

/** upsertProjectPref applies one optimistic label/hidden/parent change. */
export function upsertProjectPref(
  prefs: ProjectPrefsResponse | null,
  patch: { readonly path: string; readonly label?: string; readonly hidden?: boolean; readonly parent?: string | null },
): ProjectPrefsResponse {
  const projects = [...(prefs?.projects ?? [])];
  const index = projects.findIndex((row) => row.path === patch.path);
  const previous = index >= 0 ? projects[index] : undefined;
  const next: ProjectPref = {
    path: patch.path,
    label: patch.label !== undefined ? patch.label : (previous?.label ?? ""),
    hidden: patch.hidden !== undefined ? patch.hidden : (previous?.hidden ?? false),
    position: previous?.position ?? projects.length,
    parent: patch.parent !== undefined && patch.parent !== null ? patch.parent : (previous?.parent ?? ""),
  };
  if (index >= 0) {
    projects[index] = next;
  } else {
    projects.push(next);
  }
  return { profile: prefs?.profile ?? "default", projects };
}

/** withProjectOrder assigns positions 0..n-1 in the given top-level order. */
export function withProjectOrder(
  prefs: ProjectPrefsResponse | null,
  paths: readonly string[],
): ProjectPrefsResponse {
  let next: ProjectPrefsResponse = prefs ?? { profile: "default", projects: [] };
  paths.forEach((path, index) => {
    next = {
      profile: next.profile,
      projects: next.projects.map((row) => (row.path === path ? { ...row, position: index } : row)),
    };
    if (!next.projects.some((row) => row.path === path)) {
      next = upsertProjectPref(next, { path });
    }
  });
  return next;
}
