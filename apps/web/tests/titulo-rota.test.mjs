import assert from "node:assert/strict";
import test from "node:test";
import { classificarFoco, deveMoverFoco, podeTrocarTitulo, rotuloDoCaminho, textoDoTitulo, tituloDaTela, TITULO_BASE } from "../src/shell/titulo-rota-regras.ts";

const lista = [
  { label: "Início", to: "/" },
  { label: "Vendas", grupos: [{ itens: [{ label: "Orçamentos", to: "/orcamentos" }, { label: "Vendas", to: "/vendas" }, { label: "Entregas", to: "/vendas/entregas" }] }, { titulo: "Configurar", itens: [{ label: "Metas", to: "/vendas/x", search: { aba: "metas" } }] }] },
  { label: "Integrações", to: "/configuracoes/integracoes" },
];

test("tituloDaTela junta o nome da tela ao do produto e limpa espaços", () => {
  assert.equal(tituloDaTela("  Contas  a\n pagar "), "Contas a pagar · Nitrous ERP");
  assert.equal(tituloDaTela(""), TITULO_BASE);
  assert.equal(tituloDaTela(null), TITULO_BASE);
});

const texto = (t) => ({ nodeType: 3, textContent: t });
const el = (...filhos) => ({ nodeType: 1, textContent: filhos.map((f) => f.textContent).join(""), childNodes: filhos });

test("textoDoTitulo separa por espaço o texto dos filhos (o textContent cola «Venda nº 1» e «Concretizada»)", () => {
  const h1 = el(texto("Venda nº 1"), el(texto("Concretizada")));
  assert.equal(h1.textContent, "Venda nº 1Concretizada");
  assert.equal(textoDoTitulo(h1), "Venda nº 1 Concretizada");
  assert.equal(tituloDaTela(textoDoTitulo(h1)), "Venda nº 1 Concretizada · Nitrous ERP");
});

test("textoDoTitulo concatena os nós de texto vizinhos (o React emite um por expressão do JSX) e põe espaço só entre elementos", () => {
  assert.equal(textoDoTitulo(el(texto("Bom dia"), texto(", "), texto("Rafael"))), "Bom dia, Rafael");
  assert.equal(textoDoTitulo(el(texto("("), texto("1"), texto("/"), texto("3"), texto(")"))), "(1/3)");
  assert.equal(textoDoTitulo(el(texto("R$ "), texto("12,50"))), "R$ 12,50");
  assert.equal(textoDoTitulo(el(texto("Venda nº "), texto("1"), el(texto("Concretizada")))), "Venda nº 1 Concretizada");
  assert.equal(textoDoTitulo(el(el(texto("Venda")), el(texto("nº 1")))), "Venda nº 1");
});

test("textoDoTitulo colapsa espaços e quebras, anda em profundidade e aceita nulo ou vazio", () => {
  assert.equal(textoDoTitulo(el(texto("  Contas \n"), el(el(texto("a  pagar"))))), "Contas a pagar");
  assert.equal(textoDoTitulo(el(texto("Início"))), "Início");
  assert.equal(textoDoTitulo(el()), "");
  assert.equal(textoDoTitulo(null), "");
  assert.equal(textoDoTitulo(undefined), "");
});

test("rotuloDoCaminho escolhe o caminho mais longo e respeita a fronteira de segmento", () => {
  assert.equal(rotuloDoCaminho("/", lista), "Início");
  assert.equal(rotuloDoCaminho("/vendas", lista), "Vendas");
  assert.equal(rotuloDoCaminho("/vendas/entregas/123", lista), "Entregas");
  assert.equal(rotuloDoCaminho("/vendas/x", lista), "Vendas");
  assert.equal(rotuloDoCaminho("/vendasx", lista), null);
  assert.equal(rotuloDoCaminho("/desconhecida", lista), null);
});

test("podeTrocarTitulo não pisa no título próprio das telas de impressão", () => {
  assert.equal(podeTrocarTitulo(TITULO_BASE, null), true);
  assert.equal(podeTrocarTitulo("Vendas · Nitrous ERP", "Vendas · Nitrous ERP"), true);
  assert.equal(podeTrocarTitulo("Pedido nº 12 · Mercado", "Vendas · Nitrous ERP"), false);
});

test("deveMoverFoco: só em troca de caminho depois da primeira carga, sem voltar e sem camada aberta", () => {
  const base = { primeira: false, voltou: false, camadaAberta: false, caminhoMudou: true, foco: "corpo" };
  assert.equal(deveMoverFoco(base), true);
  assert.equal(deveMoverFoco({ ...base, primeira: true }), false);
  assert.equal(deveMoverFoco({ ...base, voltou: true }), false);
  assert.equal(deveMoverFoco({ ...base, camadaAberta: true }), false);
  assert.equal(deveMoverFoco({ ...base, caminhoMudou: false }), false);
});

test("deveMoverFoco: respeita campo com autoFocus, gatilho de camada e aceita corpo, main e link do dock", () => {
  const base = { primeira: false, voltou: false, camadaAberta: false, caminhoMudou: true };
  assert.equal(deveMoverFoco({ ...base, foco: "dentro" }), false); // autoFocus da tela
  assert.equal(deveMoverFoco({ ...base, foco: "gatilho" }), false); // menu-gaveta
  assert.equal(deveMoverFoco({ ...base, foco: "corpo", viuGatilho: true }), false); // a gaveta devolveu o foco e o perdeu entre quadros
  assert.equal(deveMoverFoco({ ...base, foco: "corpo" }), true);
  assert.equal(deveMoverFoco({ ...base, foco: "main" }), true);
  assert.equal(deveMoverFoco({ ...base, foco: "fora" }), true); // link do dock
});

test("classificarFoco", () => {
  const b = { ativo: true, ehCorpo: false, ehMain: false, dentroDoMain: false, gatilho: false };
  assert.equal(classificarFoco({ ...b, ativo: false }), "corpo");
  assert.equal(classificarFoco({ ...b, ehCorpo: true }), "corpo");
  assert.equal(classificarFoco({ ...b, ehMain: true, dentroDoMain: true }), "main");
  assert.equal(classificarFoco({ ...b, dentroDoMain: true }), "dentro");
  assert.equal(classificarFoco({ ...b, dentroDoMain: true, gatilho: true }), "gatilho");
  assert.equal(classificarFoco(b), "fora");
});
