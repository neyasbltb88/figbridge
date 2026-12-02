// exportAsync with a deadline. Figma renders exports only while its window is on screen:
// with the window minimized or covered by other windows exportAsync never settles.

const EXPORT_TIMEOUT_MS = 20000;

export const DEFAULT_EXPORT_SCALE = 2;

// The export scale of a width×height node. No scale asked: up to DEFAULT_EXPORT_SCALE, so the long
// side is at most fitSide px. A scale asked: kept unless the long side would pass maxSide px, then
// lowered to fit and scaledDown. A zero limit does not apply.
export const screenshotScale = (
  width: number,
  height: number,
  scale: number | undefined,
  fitSide: number,
  maxSide: number,
): { scale: number; scaledDown: boolean } => {
  const side = Math.max(width, height);
  if (scale == null) {
    if (!(side > 0) || !(fitSide > 0)) return { scale: DEFAULT_EXPORT_SCALE, scaledDown: false };
    return { scale: Math.min(DEFAULT_EXPORT_SCALE, fitSide / side), scaledDown: false };
  }
  if (!(side > 0) || !(maxSide > 0) || side * scale <= maxSide) return { scale, scaledDown: false };
  return { scale: maxSide / side, scaledDown: true };
};

export const exportWithTimeout = (node: any, settings: any, timeoutMs = EXPORT_TIMEOUT_MS): Promise<Uint8Array> =>
  new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      reject(
        new Error(
          `Export of "${node.name}" (${node.id}) did not finish in ${Math.round(timeoutMs / 1000)}s. ` +
            "Figma renders exports only while its window is on screen: un-minimize the Figma window, bring it in front of other windows, and retry.",
        ),
      );
    }, timeoutMs);
    node.exportAsync(settings).then(
      (bytes: Uint8Array) => {
        clearTimeout(timer);
        resolve(bytes);
      },
      (err: any) => {
        clearTimeout(timer);
        reject(err);
      },
    );
  });
