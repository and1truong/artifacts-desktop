import { describe, expect, test } from "bun:test";
import type { Result } from "../mygo.ts";
import { inboxMessage } from "./inbox.ts";

const result = (more: Partial<Result>): Result => ({ version: 1, requestId: "r", status: "applied", ...more });

describe("inboxMessage", () => {
  test("one request", () => {
    expect(inboxMessage([result({ artifactId: "report", artifactVersion: 1 })])).toBe("Added report");
    expect(inboxMessage([result({ artifactId: "report", artifactVersion: 3 })])).toBe("Updated report to version 3");
    expect(inboxMessage([result({ status: "refused", error: "bad id" })])).toBe("Command line request refused: bad id");
  });

  test("several", () => {
    expect(inboxMessage([result({}), result({})])).toBe("Command line requests: 2 applied");
    expect(inboxMessage([result({}), result({ status: "refused" })])).toBe("Command line requests: 1 applied, 1 refused");
  });
});
