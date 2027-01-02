import assert from "node:assert/strict";
import { test } from "node:test";
import { analisar, avaliar } from "./check-registro.mjs";

test("conta a chamada sem contexto e ignora a com contexto, comentário e texto", () => {
  const fonte = [
    "package x",
    "func f() {",
    '\tslog.Error("a", "err", err)',
    '\tslog.ErrorContext(ctx, "b")',
    '\t// slog.Warn("comentário")',
    '\ts := "slog.Info("',
    '\tslog.Debug("c")',
    "}",
  ].join("\n");
  assert.deepEqual(analisar(fonte), [3, 7]);
});

test("vê With, Default, Log e o contexto vazio", () => {
  const fonte = [
    "package x",
    "func f() {",
    '\tslog.With("a", f(x)).Info("b")',
    '\tslog.Default().Warn("c")',
    '\tslog.InfoContext(context.Background(), "d")',
    '\tslog.Log(context.TODO(), slog.LevelInfo, "e")',
    '\tslog.LogAttrs(context.Background(), slog.LevelInfo, "f")',
    '\tslog.Default().With("g", 1).ErrorContext(ctx, "h")',
    '\tslog.Log(ctx, slog.LevelInfo, "i")',
    "}",
  ].join("\n");
  assert.deepEqual(analisar(fonte), [3, 4, 5, 6, 7]);
});

test("arquivo novo ou acima do teto reprova; abaixo só avisa", () => {
  assert.equal(avaliar({ "api/a.go": [1] }, {}).erros.length, 1);
  assert.equal(avaliar({ "api/a.go": [1, 2] }, { "api/a.go": { max: 1 } }).erros.length, 1);
  const r = avaliar({ "api/a.go": [1] }, { "api/a.go": { max: 2 }, "api/b.go": { max: 1 } });
  assert.equal(r.erros.length, 0);
  assert.equal(r.avisos.length, 2);
});
