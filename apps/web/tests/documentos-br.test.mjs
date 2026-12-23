import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { cpfComLetra, cpfDigitado, docAlfa, documentoAoTrocarTipo, formatDoc, limparCNPJ, maskCNPJ, maskCPF, validarCNPJ, validarCPF } from "../src/lib/format.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.

// TEST-104: os documentos do web «espelham» `br.ValidCPF`/`br.ValidCNPJ`. Aqui o espelho é conferido contra o Go.
// Fonte dos vetores de CNPJ: api/internal/platform/br/br_test.go (TestValidCNPJ), lido como texto abaixo, para não
// copiar e divergir. São dados de teste do Go, nunca documento de cliente (regra 10).
// Os CPFs vêm do mesmo pacote: «529.982.247-25» (semente de br_fuzz_test.go) e «12345678909» (FormatDoc em br_test.go).
// Os demais CPFs/CNPJs foram derivados à mão (soma ponderada, módulo 11, valor do caractere = ASCII - 48) fora do código
// testado: ver os comentários de cada linha.
const GO = readFileSync(new URL("../../../api/internal/platform/br/br_test.go", import.meta.url), "utf8");

function literais(bloco) {
  // `\b` evita casar «validos» dentro de «invalidos»; o bloco vai até o `}` que fecha a lista (uma tabulação).
  const m = new RegExp(`\\b${bloco}\\s*:=\\s*\\[\\]string\\{([\\s\\S]*?)\\n\\t\\}`).exec(GO);
  assert.ok(m, `bloco ${bloco} não achado em br_test.go: o formato do arquivo Go mudou, ajuste o extrator`);
  // Tira o comentário de fim de linha antes de ler os literais: aspas dentro de um comentário não viram vetor.
  const achados = [...m[1].replace(/\/\/.*$/gm, "").matchAll(/"([^"]*)"/g)].map((x) => x[1]);
  assert.ok(achados.length > 0, `bloco ${bloco} sem nenhum literal: o formato do arquivo Go mudou`);
  return achados;
}
const validosGo = literais("validos");
const invalidosGo = literais("invalidos");

test("os vetores lidos do Go são os esperados (guarda do extrator)", () => {
  // Contagem exata de hoje (6 válidos, 9 inválidos): vetor novo no Go obriga a olhar aqui, em vez de passar sem ninguém ver.
  assert.equal(validosGo.length, 6, "vetores válidos lidos do Go");
  assert.equal(invalidosGo.length, 9, "vetores inválidos lidos do Go");
  assert.ok(validosGo.includes("12.ABC.345/01DE-35") && invalidosGo.includes("") && invalidosGo.includes("12.ABC.345/01DE-355"));
});

test("validarCNPJ aceita todo CNPJ válido do Go (numérico, alfanumérico, minúsculo)", () => {
  for (const c of validosGo) assert.equal(validarCNPJ(c), true, c);
});

test("validarCNPJ recusa todo CNPJ inválido do Go (DV, letra no DV, raiz, tamanho incluindo o excesso «…-355», repetidos)", () => {
  for (const c of invalidosGo) assert.equal(validarCNPJ(c), false, JSON.stringify(c));
});

test("validarCNPJ: alfanuméricos derivados à mão, e DV trocado", () => {
  // 12 posições + DV (pesos 5..2,9..2 e 6..2,9..2; valor = ASCII - 48): 12ABC34501DE→35, AB1CD2EF3GH4→90, ZZZZZZZZZZZZ→62.
  for (const c of ["12ABC34501DE35", "AB1CD2EF3GH490", "ZZZZZZZZZZZZ62", "AB.1CD.2EF/3GH4-90", "ab1cd2ef3gh490"]) assert.equal(validarCNPJ(c), true, c);
  for (const c of ["12ABC34501DE34", "AB1CD2EF3GH491", "AB1CD2EF3GH480", "ZZZZZZZZZZZZ60", "AB1CD2EF3GH4A0"]) assert.equal(validarCNPJ(c), false, c);
  // Numéricos: 114447770001→61, 000000000001→91 (ambos do mesmo Go) e 123456780001→95.
  assert.equal(validarCNPJ("11.444.777/0001-61"), true);
  assert.equal(validarCNPJ("12345678000195"), true);
  assert.equal(validarCNPJ("12345678000196"), false);
  assert.equal(validarCNPJ(null), false);
  assert.equal(validarCNPJ(undefined), false);
});

// ROB-110: o web passou a conferir antes de limpar, como o `br.ValidCNPJ`: caractere fora de [0-9A-Za-z./- ] (`docPermitido`) ou
// documento sem exatamente 14 posições é inválido; o web não corta mais em 14 nem descarta o caractere. (Era a «DIVERGÊNCIA web x Go».)
test("validarCNPJ recusa caractere fora de [0-9A-Za-z./- ] mesmo com 14 posições válidas (TestCNPJRecusaCaracteresProibidos do Go)", () => {
  // Os três sufixos do teste do Go («!», «é», NUL) e mais alguns; em qualquer posição.
  for (const x of ["!", "\u00e9", "\u0000", "_", "\u0661", "\t", "\n", "\u00a0", "\\", "#"]) {
    assert.equal(validarCNPJ("12ABC34501DE35" + x), false, JSON.stringify(x));
    assert.equal(validarCNPJ(x + "12ABC34501DE35"), false, JSON.stringify(x));
    assert.equal(validarCNPJ("12ABC3" + x + "4501DE35"), false, JSON.stringify(x));
  }
});

test("validarCNPJ aceita os separadores do Go (. / - e espaço) em qualquer posição", () => {
  for (const c of [" 12.abc.345/01de-35 ", "12 ABC 345 01DE 35", "1-2.A/B.C-3.4/5.0-1.D/E-3.5", "11 222 333 0001 81"]) assert.equal(validarCNPJ(c), true, c);
});

test("validarCNPJ não corta em 14: excesso e falta recusam, vazio e só separadores também", () => {
  for (const c of ["12ABC34501DE35999", "12ABC34501DE355", "12ABC34501DE3", "", " ", "./-"]) assert.equal(validarCNPJ(c), false, JSON.stringify(c));
});

test("a máscara segue limpando ao digitar e o valor já limpo continua válido (validar não é limpar)", () => {
  assert.equal(limparCNPJ("12ABC34501DE35!"), "12ABC34501DE35");
  assert.equal(maskCNPJ("12abc34501de35é"), "12.ABC.345/01DE-35");
  assert.equal(validarCNPJ(limparCNPJ("12.ABC.345/01DE-35!")), true);
  assert.equal(validarCNPJ(maskCNPJ("12abc34501de35")), true);
});

test("validarCPF: válidos (do Go e derivados) com e sem máscara", () => {
  // 529982247→25 e 123456789→09 (Go); 111444777→35, 987654321→00 derivados à mão.
  for (const c of ["529.982.247-25", "52998224725", "123.456.789-09", "12345678909", "111.444.777-35", "98765432100"]) assert.equal(validarCPF(c), true, c);
  // 1º DV com resto 10 vale 0 (100000001→08) e 2º DV com resto 10 vale 0 (000000018→30).
  assert.equal(validarCPF("10000000108"), true);
  assert.equal(validarCPF("00000001830"), true);
});

test("validarCPF: inválidos (DV trocado, tamanho, repetidos, vazio)", () => {
  for (const c of ["529.982.247-24", "52998224726", "52998224735", "12345678900", "10000000109", "00000001831"]) assert.equal(validarCPF(c), false, c);
  for (const c of ["5299822472", "529982247251", "", "abc", "000.000.000-00", "11111111111", "99999999999"]) assert.equal(validarCPF(c), false, JSON.stringify(c));
  assert.equal(validarCPF(null), false);
  assert.equal(validarCPF(undefined), false);
});

test("docAlfa e limparCNPJ: maiúsculas, sem pontuação, 12 alfanuméricos + 2 dígitos", () => {
  // Igual a TestDocCNPJEFormatDoc do Go: DocCNPJ(" 12.abc.345/01de-35 ") = «12ABC34501DE35».
  assert.equal(docAlfa(" 12.abc.345/01de-35 "), "12ABC34501DE35");
  assert.equal(docAlfa(null), "");
  assert.equal(limparCNPJ(" 12.abc.345/01de-35 "), "12ABC34501DE35");
  assert.equal(limparCNPJ("11.222.333/0001-81"), "11222333000181");
  assert.equal(limparCNPJ("12ABC34501DE35999"), "12ABC34501DE35", "corta em 14");
  assert.equal(limparCNPJ("12ABC34501DEXY"), "12ABC34501DE", "letra nas posições do DV é descartada");
  assert.equal(limparCNPJ(undefined), "");
});

test("formatDoc: CPF, CNPJ numérico e alfanumérico (maiúsculo mesmo com minúsculas), como br.FormatDoc", () => {
  assert.equal(formatDoc("12ABC34501DE35"), "12.ABC.345/01DE-35");
  assert.equal(formatDoc("12abc34501de35"), "12.ABC.345/01DE-35");
  assert.equal(formatDoc("11222333000181"), "11.222.333/0001-81");
  assert.equal(formatDoc("12345678909"), "123.456.789-09");
  assert.equal(formatDoc("123.456.789-09"), "123.456.789-09", "já formatado continua igual");
  assert.equal(formatDoc("12.ABC.345/01DE-35"), "12.ABC.345/01DE-35");
  // Fora de 11/14 devolve o original; vazio e nulo viram «».
  assert.equal(formatDoc("123"), "123");
  assert.equal(formatDoc(null), "");
  assert.equal(formatDoc(undefined), "");
  assert.equal(formatDoc(""), "");
});

test("maskCNPJ: máscara progressiva, não apaga a letra e põe em maiúsculas", () => {
  const alvo = "12.ABC.345/01DE-35";
  const alfa = "12ABC34501DE35";
  // Digitar um caractere por vez: cada prefixo é um prefixo da máscara final (sem separador sobrando).
  const passos = ["1", "12", "12.A", "12.AB", "12.ABC", "12.ABC.3", "12.ABC.34", "12.ABC.345", "12.ABC.345/0", "12.ABC.345/01", "12.ABC.345/01D", "12.ABC.345/01DE", "12.ABC.345/01DE-3", alvo];
  for (let n = 1; n <= alfa.length; n++) assert.equal(maskCNPJ(alfa.slice(0, n)), passos[n - 1], `${n} caracteres`);
  assert.equal(maskCNPJ("12abc34501de35"), alvo);
  assert.equal(maskCNPJ(alvo), alvo, "idempotente");
  assert.equal(maskCNPJ("12ABC34501DE35999"), alvo, "corta em 14");
  assert.equal(maskCNPJ("11222333000181"), "11.222.333/0001-81");
  assert.equal(maskCNPJ(""), "");
  // Letra no DV é descartada (o DV é numérico).
  assert.equal(maskCNPJ("12ABC34501DEZ5"), "12.ABC.345/01DE-5");
});

test("maskCPF: máscara progressiva e só dígitos", () => {
  const passos = ["1", "12", "123", "123.4", "123.45", "123.456", "123.456.7", "123.456.78", "123.456.789", "123.456.789-0", "123.456.789-09"];
  for (let n = 1; n <= 11; n++) assert.equal(maskCPF("12345678909".slice(0, n)), passos[n - 1], `${n} dígitos`);
  assert.equal(maskCPF("123.456.789-09"), "123.456.789-09");
  assert.equal(maskCPF("123456789099999"), "123.456.789-09", "corta em 11");
  assert.equal(maskCPF("abc"), "");
  assert.equal(maskCPF(""), "");
});

test("a máscara e a validação se compõem: máscara de um válido continua válido", () => {
  for (const c of ["12ABC34501DE35", "11222333000181", "AB1CD2EF3GH490"]) assert.equal(validarCNPJ(maskCNPJ(c)), true, c);
  for (const c of ["52998224725", "12345678909"]) assert.equal(validarCPF(maskCPF(c)), true, c);
  for (const c of ["12ABC34501DE35", "11222333000181"]) assert.equal(validarCNPJ(formatDoc(c)), true, c);
});

test("validarCPF: mesmo critério do Go (Digits ASCII; não recusa pontuação nem lixo ao redor, como br.ValidCPF)", () => {
  for (const c of [" 529 982 247 25 ", "529.982.247-25!"]) assert.equal(validarCPF(c), true, JSON.stringify(c));
  assert.equal(validarCPF("\u0665\u0662\u0669\u0669\u0668\u0662\u0662\u0634\u0667\u0662\u0665"), false, "dígitos não ASCII não contam");
});

test("ROB-138: letra no meio do documento não é CPF; o campo guarda só os números no resto", () => {
  for (const s of ["12.ABC.345/01DE-35", "12.ahd.345/0001-98", "529.982.a47-25"]) {
    assert.equal(cpfComLetra(s), true, s);
    assert.equal(cpfDigitado(s), s, "o texto colado fica como veio: o servidor recusa");
  }
  for (const s of ["", "529.982.247-25", "123.456.789-09a"]) assert.equal(cpfComLetra(s), false, s);
  assert.equal(cpfDigitado("529.982.247-25"), "52998224725");
  assert.equal(cpfDigitado("123.456.789-09a"), "12345678909", "letra digitada no fim não fica escondida no estado");
  assert.equal(cpfDigitado("11.222.333/0001-81"), "11222333000181", "nada é cortado: 14 números continuam um CPF inválido");
});

test("ROB-138: cpfComLetra dá a mesma resposta que o br.CPFComLetra nos vetores do Go", () => {
  const go = readFileSync(new URL("../../../api/internal/platform/br/cpf_letra_test.go", import.meta.url), "utf8");
  const vetores = [...go.matchAll(/^\t\t\{"([^"\\]*)", (true|false)\},$/gm)];
  assert.ok(vetores.length >= 17, `só ${vetores.length} vetores lidos`);
  for (const [, entrada, quer] of vetores) assert.equal(cpfComLetra(entrada), quer === "true", JSON.stringify(entrada));
});

test("ROB-138: CPF colado com rótulo ou texto solto continua virando só números", () => {
  for (const s of ["CPF: 529.982.247-25", "cpf 529.982.247-25 (meu)", "meu CPF:529.982.247-25", "nº 529.982.247-25"]) assert.equal(cpfDigitado(s), "52998224725", s);
});

test("ROB-138: trocar para pessoa física limpa o documento com letras", () => {
  assert.equal(documentoAoTrocarTipo("12ABC34501DE35", "PJ", "PF"), "");
  assert.equal(documentoAoTrocarTipo("12ABC", "PJ", "PF"), "", "CNPJ digitado pela metade também");
  assert.equal(documentoAoTrocarTipo("AB-12345", "EX", "PF"), "");
  assert.equal(documentoAoTrocarTipo("12345678909", "PJ", "PF"), "12345678909");
  assert.equal(documentoAoTrocarTipo("12ABC34501DE35", "PF", "PJ"), "12ABC34501DE35");
  assert.equal(documentoAoTrocarTipo("CPF: 529.982.247-25", "PF", "PF"), "CPF: 529.982.247-25", "clicar no tipo já escolhido não apaga");
  assert.equal(documentoAoTrocarTipo(undefined, "PJ", "PF"), undefined);
});
