import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { runInNewContext } from "node:vm";

const html = readFileSync(new URL("./score.html", import.meta.url), "utf8");
const logic = html.slice(html.indexOf("const priority ="), html.indexOf("function glyph("));
const { cluster, priority, describe } = runInNewContext(logic + "\n({ cluster, priority, describe })");

function point(x, event = "delivered") {
  return { x, event, rank: priority[event] || 0 };
}

test("separate bursts stay distinct even as each burst doubles in size", () => {
  const points = [1, 2, 4, 8, 16, 32].flatMap((n, i) =>
    Array.from({ length: n }, () => point(i * 23)));
  const groups = cluster(points);
  assert.equal(groups.length, 3);
  assert.deepEqual(Array.from(groups.flatMap(g => g.members)), points);
  for (let i = 1; i < groups.length; i++) {
    assert.ok(groups[i].x - groups[i - 1].x >= 24);
  }
});

test("ordinary activity uses the median and leaves room for the next target", () => {
  assert.equal(cluster([point(0), point(4), point(20)])[0].x, 4);
  assert.equal(cluster([point(0), point(10)])[0].x, 5);
  const groups = cluster([point(0), point(10), point(24)]);
  assert.deepEqual(Array.from(groups, g => g.x), [0, 24]);
  assert.equal(cluster([]).length, 0);
});

test("milestones retain their positions and the breakdown includes every event", () => {
  const points = [point(1), point(3, "decided"), point(5, "blocked"), point(29, "shipped")];
  const groups = cluster(points);
  assert.deepEqual(Array.from(groups, g => g.x), [5, 29]);
  assert.equal(groups[0].lead.event, "blocked");
  assert.equal(groups[1].lead.event, "shipped");
  assert.match(describe(groups[0].members), /1 delivered\n1 decided\n1 blocked/);
  assert.equal(cluster(points.slice(0, 2))[0].lead.event, "decided");
});
