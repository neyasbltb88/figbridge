// Plugin core — entry point, UI bootstrap, and request dispatch.

import { handleReadRequest, clearComponentScanCache } from "./read-handlers";
import { handleWriteRequest } from "./write-handlers";
import { handleTypedRequest } from "./typed-tools";
import { handleLintRequest } from "./lint-handler";
import { runUserCode } from "./exec-runtime";
import { CallQueue, CallLog, type CallInfo } from "./queue";
import { beginProgress, endProgress } from "./progress";

const EXEC_SETTING_KEY = "execEnabled";

// use_figma is on unless the user unticked "Allow code execution" in the plugin window.
let execEnabled = true;

const sendStatus = () => {
  figma.ui.postMessage({
    type: "plugin-status",
    payload: {
      fileName: figma.root.name,
      selectionCount: figma.currentPage.selection.length,
      execEnabled,
    },
  });
};

const sendQueueStatus = () => {
  figma.ui.postMessage({
    type: "queue-status",
    payload: { ...queue.snapshot(), oldest: callLog.oldest(), recent: callLog.recent() },
  });
};

// After a progress update the server waits at least this long (progressTimeout in bridge.go).
const PROGRESS_TIMEOUT_MS = 60000;

// Scripts share the per-call context, so they run one at a time.
const queue = new CallQueue({ onChange: sendQueueStatus });
const callLog = new CallLog();

const handleRequest = async (request: any) => {
  const call: CallInfo = { type: request.type, requestId: request.requestId, timeoutMs: request.timeoutMs };
  const runExclusive = <T>(job: () => Promise<T>): Promise<T> => queue.run(call, job);
  callLog.begin(call);
  sendQueueStatus();
  let error: string | undefined;
  try {
    if (request.type === "use_figma") {
      await execSettingLoaded;
      if (!execEnabled)
        throw new Error(
          'Code execution is turned off in the FigBridge plugin window ("Allow code execution"). ' +
            "Ask the user to tick it, or use the typed tools instead.",
        );
      const code = request.params && request.params.code;
      if (typeof code !== "string" || code.trim() === "") throw new Error("code is required");
      let data: unknown;
      try {
        data = await runExclusive(() => runUserCode(code));
      } finally {
        // A script may have changed the document before failing.
        clearComponentScanCache();
      }
      return {
        type: request.type,
        requestId: request.requestId,
        data,
      };
    }
    // Reads keep the component scan cache; writes clear it so the next search sees the change.
    const readResult = await handleReadRequest(request);
    if (readResult !== null) return readResult;
    const lintResult = await handleLintRequest(request);
    if (lintResult !== null) return lintResult;
    // Writes share use_figma's queue: the typed tools run the $fig engine under a call context.
    let result: any;
    try {
      result = await runExclusive(async () => {
        // A long create_tree reports built nodes, so the server keeps waiting while it moves.
        beginProgress(call.requestId, (message) => {
          queue.touch(call.requestId, PROGRESS_TIMEOUT_MS);
          figma.ui.postMessage(message);
          sendQueueStatus();
        });
        try {
          return (await handleTypedRequest(request)) ?? (await handleWriteRequest(request));
        } finally {
          endProgress(call.requestId);
        }
      });
    } finally {
      clearComponentScanCache();
    }
    if (result === null)
      throw new Error(`Unknown request type: ${request.type}`);
    return result;
  } catch (err) {
    error = err instanceof Error ? err.message : String(err);
    return { type: request.type, requestId: request.requestId, error };
  } finally {
    callLog.end(call.requestId, error);
    sendQueueStatus();
  }
};

figma.showUI(__html__, { width: 320, height: 340, themeColors: true });
sendStatus();

// use_figma waits for this, so a saved "off" holds from the plugin's first moment.
const execSettingLoaded = figma.clientStorage
  .getAsync(EXEC_SETTING_KEY)
  .then((stored) => {
    if (typeof stored === "boolean") execEnabled = stored;
  })
  .catch(() => {})
  .then(sendStatus);

figma.on("selectionchange", () => {
  sendStatus();
});

figma.ui.onmessage = async (message) => {
  if (message.type === "ui-ready") {
    sendStatus();
    sendQueueStatus();
    return;
  }
  if (message.type === "reset-queue") {
    queue.reset();
    return;
  }
  if (message.type === "set-exec-enabled") {
    execEnabled = !!message.enabled;
    sendStatus();
    await figma.clientStorage.setAsync(EXEC_SETTING_KEY, execEnabled).catch(() => {});
    return;
  }
  if (message.type === "server-request") {
    const response = await handleRequest(message.payload);
    try {
      figma.ui.postMessage(response);
    } catch (err) {
      figma.ui.postMessage({
        type: response.type,
        requestId: response.requestId,
        error: err instanceof Error ? err.message : String(err),
      });
    }
  }
};
