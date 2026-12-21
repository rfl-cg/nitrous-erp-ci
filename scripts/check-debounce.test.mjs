import assert from "node:assert/strict";
import test from "node:test";
import { analisar } from "./check-debounce.mjs";

test("pega o atraso de digitação escrito à mão", () => {
  assert.equal(analisar("useEffect(() => {\n  const t = setTimeout(() => setBusca(q), 250);\n  return () => clearTimeout(t);\n}, [q]);").length, 1);
  assert.equal(analisar("const t = setTimeout(() => setQ(texto.trim()), 120);").length, 1);
  assert.equal(analisar("const t = window.setTimeout(() => setX(v), ms);").length, 0, "ms não literal: não é o formato conhecido");
});
test("ignora timer de dica, de saída e de animação", () => {
  assert.equal(analisar("const t = setTimeout(() => setDica(false), 2500);").length, 0);
  assert.equal(analisar("const t = setTimeout(() => setSaindo(false), 180);").length, 0);
  assert.equal(analisar("setTimeout(() => setSalvo(null), 1600);").length, 0);
  assert.equal(analisar("setTimeout(() => setChegou(new Set()), 480);").length, 0, "sem `const t =`: não é o efeito de debounce");
});
test("aceita // debounce:ok com motivo, na linha ou na anterior, e não conta comentário", () => {
  assert.equal(analisar("// debounce:ok o leitor preenche sem esperar\nconst t = setTimeout(() => setQ(x), 120);").length, 0);
  assert.equal(analisar("const t = setTimeout(() => setQ(x), 120); // debounce:ok motivo").length, 0);
  assert.equal(analisar("// debounce:ok\nconst t = setTimeout(() => setQ(x), 120);").length, 1, "sem motivo não vale");
  assert.equal(analisar("// const t = setTimeout(() => setQ(x), 120);").length, 0);
});

const efeito = (corpo, dep = "q") => `useEffect(() => {\n${corpo}\n  }, [${dep}]);`;
test("pega o timer com bloco, vários setters e sem const, dentro de useEffect com clearTimeout", () => {
  assert.equal(analisar(efeito("    const t = setTimeout(() => {\n      setTermo(busca.trim());\n      setPage(1);\n    }, 300);\n    return () => clearTimeout(t);")).length, 1);
  assert.equal(analisar(efeito("    const t = setTimeout(() => (setBusca(q), setPage(1)), 250);\n    return () => clearTimeout(t);")).length, 1);
  assert.equal(analisar(efeito("    timer.current = window.setTimeout(() => { setX(valor); }, 250);\n    return () => clearTimeout(timer.current);")).length, 1);
});
test("não pega efeito sem clearTimeout, com setter literal ou sem dependência", () => {
  assert.equal(analisar(efeito("    setTimeout(() => { setX(valor); }, 250);")).length, 0);
  assert.equal(analisar(efeito("    const t = setTimeout(() => { setSaindo(false); setX(null); }, 180);\n    return () => clearTimeout(t);")).length, 0);
  assert.equal(analisar("useEffect(() => {\n  const t = setTimeout(() => { setX(valor); }, 250);\n  return () => clearTimeout(t);\n}, []);").length, 0);
});
test("// debounce:ok vale também para o formato com bloco", () => {
  assert.equal(analisar(efeito("    // debounce:ok motivo\n    const t = setTimeout(() => {\n      setX(valor);\n    }, 250);\n    return () => clearTimeout(t);")).length, 0);
});
test("não pega o timer que dispara chamada à API com controle de corrida", () => {
  assert.equal(analisar(efeito("    const t = setTimeout(() => {\n      api.call(x).then((r) => setCalc(r)).catch(() => setCalc(null));\n    }, 400);\n    return () => clearTimeout(t);", "entrada")).length, 0);
});
test("pega o timer que grava estado e também percorre uma lista (forEach/then soltos não isentam)", () => {
  assert.equal(analisar(efeito("    const t = setTimeout(() => { setX(v); items.forEach((i) => i.ok()); }, 250);\n    return () => clearTimeout(t);")).length, 1);
  assert.equal(analisar(efeito("    const t = setTimeout(() => { setX(v); p.then(() => 1); }, 250);\n    return () => clearTimeout(t);")).length, 1);
});
test("isenta o timer que chama mutate ou fetch", () => {
  assert.equal(analisar(efeito("    const t = setTimeout(() => { mutate(v); setX(v); }, 250);\n    return () => clearTimeout(t);")).length, 0);
  assert.equal(analisar(efeito("    const t = setTimeout(() => { fetch(u).then((r) => setX(r)); }, 250);\n    return () => clearTimeout(t);")).length, 0);
});
