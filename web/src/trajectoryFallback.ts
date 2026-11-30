// The trajectory endpoint is allowed to be absent while the live adapter is
// still being finished. In that case the trajectory tab keeps its layout and
// shows the committed sample instead of an empty screen.

import trajectoryFixture from "./fixtures/trajectory.json";
import type { TrajectoryResponse } from "./types";

export const fallbackTrajectory = trajectoryFixture as unknown as TrajectoryResponse;

export function isTrajectoryUnavailable(error: unknown): boolean {
  if (typeof error !== "object" || error === null) {
    return false;
  }
  const status = "status" in error ? error.status : undefined;
  const code = "code" in error ? error.code : undefined;
  return status === 404 || status === 501 || code === "not_found";
}
