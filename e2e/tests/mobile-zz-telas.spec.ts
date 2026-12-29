import { mkdirSync, writeFileSync } from "node:fs";
import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { aplicarTema, medirLayout, rolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// Gerado por ~/nitrous-cache/bin/telas.sh: não vai para nenhum ramo. Modo «caixas» mede cada elemento; modo «fotos» grava as imagens.
const MODO = "caixas" as "caixas" | "fotos";
const TELAS = [{"nome": "conciliacao", "rota": "/financeiro/conciliacao", "abrir": []}, {"nome": "conciliacao-regras", "rota": "/financeiro/conciliacao/regras", "abrir": []}, {"nome": "conciliacao-cartoes", "rota": "/financeiro/conciliacao/cartoes", "abrir": []}] as { nome: string; rota: string; abrir: string[] }[];
const DEST = "test-results/telas";
const LARGURAS: Record<string, [number, number][]> = {
  desktop: [[1920, 1080], [1366, 768]], "tablet-paisagem": [[1180, 820]], "tablet-1024": [[1024, 768]], "tablet-retrato": [[820, 1180]], celular: [[390, 844]], "celular-pequeno": [[360, 740]],
};

test("telas", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo * 4);
  const perfil = info.project.name, email = emailUnico("zztelas", info);
  await cadastrarEmpresa(page, "Empresa Telas", email, { nome: "Admin Telas" });
  const api = await apiLogada(page.request, email);
  const { get, post } = api;
  const ids: Record<string, string> = {};
  const loja = (await get("/lojas"))[0].id, tabela = (await get("/tabelas-preco")).find((t: { padrao: boolean }) => t.padrao).id;
  const produto = async (nome: string, valor: string) => (await post("/produtos", { nome, custo: "3.00", precos: [{ tabela_id: tabela, valor }], lojas: [{ loja_id: loja, atual: "50" }] })).id;
  ids.produto = await produto("Arroz tipo 1 5 kg", "27.90");
  await produto("Biscoito recheado sabor chocolate com avelã e cobertura ao leite, pacote econômico 1,2 kg", "1234567.89");
  const endereco = [{ principal: true, logradouro: "Rua das Acácias", numero: "120", bairro: "Centro", cidade: "Vitória", uf: "ES" }];
  ids.cliente = (await post("/clientes", { tipo_pessoa: "PF", nome: "Ana Souza Mercearia", documento: "52998224725", celular: "27999991234", limite_credito: "9000000.00", enderecos: endereco })).id;
  await post("/clientes", { tipo_pessoa: "PF", nome: "Comercial de Alimentos e Bebidas Nossa Senhora da Conceição Aparecida do Vale do Paraíba Ltda", documento: "12345678909" });
  ids.fornecedor = (await post("/fornecedores", { tipo_pessoa: "PF", nome: "Distribuidora Norte", documento: "52998224725" })).id;
  ids.transportadora = (await post("/transportadoras", { tipo_pessoa: "PF", nome: "Rápido Sul", documento: "12345678909" })).id;
  const preparo = async () => { const { contaBancaria, formaDePagamento, planoDeContas } = await import("./helpers/financeiro-api");
const contaId = await contaBancaria(api);
const formaId = await formaDePagamento(api, "boleto");
const receita = await planoDeContas(api, "receita");
const despesa = await planoDeContas(api, "despesa");
await post("/financeiro/contas-a-pagar", {
  descricao: "Distribuidora Boa Safra Compra 318",
  competencia: "2026-11-01",
  vencimento: "2026-11-10",
  valor: "640,00",
  plano_conta_id: despesa,
  forma_pagamento_id: formaId,
  conta_bancaria_id: contaId,
});
await post("/financeiro/contas-a-receber", {
  descricao: "Mercadinho São Jorge Pedido 812",
  competencia: "2026-11-01",
  vencimento: "2026-11-12",
  valor: "1234567,89",
  plano_conta_id: receita,
  forma_pagamento_id: formaId,
  conta_bancaria_id: contaId,
});
await post("/financeiro/conciliacao/regras", {
  nome: "Tarifas do banco",
  texto: "TARIFA",
  sentido: "saida",
  valor_max: "100,00",
  acao: "criar",
  plano_conta_id: despesa,
  forma_pagamento_id: formaId,
});
const corpoOfx = [
  "OFXHEADER:100", "DATA:OFXSGML", "VERSION:102", "SECURITY:NONE", "ENCODING:USASCII", "CHARSET:1252", "COMPRESSION:NONE", "OLDFILEUID:NONE", "NEWFILEUID:NONE",
  "<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>BRL<BANKACCTFROM><BANKID>001<ACCTID>12345-6<ACCTTYPE>CHECKING</BANKACCTFROM><BANKTRANLIST><DTSTART>20261110<DTEND>20261112",
  "<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20261110<TRNAMT>-640.00<FITID>T1<MEMO>PIX ENVIADO BOA SAFRA</STMTTRN>",
  "<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20261111<TRNAMT>-49.90<FITID>T2<MEMO>TARIFA PACOTE DE SERVICOS</STMTTRN>",
  "<STMTTRN><TRNTYPE>CREDIT<DTPOSTED>20261112<TRNAMT>1234567.89<FITID>T3<MEMO>PIX RECEBIDO MERCADINHO SAO JORGE COMERCIO DE ALIMENTOS LTDA</STMTTRN>",
  "</BANKTRANLIST><LEDGERBAL><BALAMT>1233877.99<DTASOF>20261112</LEDGERBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>",
].join("\n");
const imp = await page.request.post("/v1/financeiro/extratos", {
  headers: api.cabecalho,
  multipart: { conta_id: contaId, arquivo: { name: "extrato-telas.ofx", mimeType: "application/x-ofx", buffer: Buffer.from(corpoOfx, "latin1") } },
});
expect(imp.ok(), await imp.text()).toBeTruthy();
ids.extrato = ((await imp.json()) as { extrato_id: string }).extrato_id;
const xmlStone = `<?xml version="1.0" encoding="utf-8"?><Conciliation><Header><ReferenceDate>20261110</ReferenceDate></Header><FinancialTransactionsAccounts><Transaction><Events><Captures>1</Captures></Events><AcquirerTransactionKey>TELASNSU01</AcquirerTransactionKey><PaymentMethod>Card</PaymentMethod><Card><Brand>Visa</Brand><Product>Credit</Product></Card><Installments><Installment><InstallmentNumber>1</InstallmentNumber><GrossAmount>320.000000</GrossAmount><NetAmount>309.600000</NetAmount><ExpectedPaymentDate>20261112</ExpectedPaymentDate><MdrAmount>10.400000</MdrAmount></Installment></Installments></Transaction></FinancialTransactionsAccounts></Conciliation>`;
const impStone = await page.request.post("/v1/financeiro/cartoes/adquirentes/stone/arquivo", {
  headers: api.cabecalho,
  multipart: { arquivo: { name: "stone-telas.xml", mimeType: "application/xml", buffer: Buffer.from(xmlStone) } },
});
expect(impStone.ok(), await impStone.text()).toBeTruthy();
 };
  await preparo();
  mkdirSync(DEST, { recursive: true });
  const caixas: Record<string, string[]> = {}, problemas: string[] = [], faltou: string[] = [];
  const retrato = () => page.evaluate(() => [...document.querySelectorAll<HTMLElement>("body *")].filter((el) => el.getClientRects().length && getComputedStyle(el).visibility !== "hidden" && !el.closest("svg *, .toasts, .toast, [role=status]")).map((el) => {
    const r = el.getBoundingClientRect(), c = typeof el.className === "string" ? el.className.trim().replace(/\s+/g, ".") : "", e = getComputedStyle(el);
    if (el.classList.contains("mlj")) return `logo-da-loja|${Math.round(r.x)},${Math.round(r.y)},${Math.round(r.width)}x${Math.round(r.height)}|`;
    return `${el.tagName.toLowerCase()}.${c}|${Math.round(r.x)},${Math.round(r.y)},${Math.round(r.width)}x${Math.round(r.height)}|${e.color},${e.backgroundColor},${e.fontSize},${e.fontWeight}`;
  }));
  for (const [w, h] of LARGURAS[perfil]) {
    await page.setViewportSize({ width: w, height: h });
    for (const t of TELAS) {
      const rota = t.rota.replace(/\{(\w+)\}/g, (_, k: string) => ids[k] ?? `sem-${k}`);
      try {
        await page.goto(rota);
        await expect(page.locator("main, .campo, [data-testid]").filter({ visible: true }).first()).toBeVisible();
        await semEsqueleto(page);
        for (const b of t.abrir) {
          await page.getByRole("button", { name: b }).or(page.getByRole("link", { name: b })).or(page.getByRole("tab", { name: b })).or(page.getByTestId(b)).filter({ visible: true }).first().click();
          await assentar(page);
        }
        // só conta o indicador que a pessoa vê: painel lateral fechado fica fora da janela com o seu
        await expect.poll(() => page.evaluate(() => [...document.querySelectorAll<HTMLElement>(".spinner")].filter((el) => {
          const r = el.getBoundingClientRect(), x = r.x + r.width / 2, y = r.y + r.height / 2; const alvo = document.elementFromPoint(x, y);
          return !!r.width && !!alvo && (alvo === el || el.contains(alvo) || alvo.contains(el));
        }).length), { timeout: 20_000 }).toBe(0);
        await page.evaluate(() => document.fonts.ready);
        let antes = "", linhas: string[] = [];
        await expect.poll(async () => { await assentar(page); linhas = await retrato(); const j = linhas.join("\n"), igual = j === antes; antes = j; return igual; }, { intervals: [1200], timeout: 30_000 }).toBe(true);
        if (linhas.length < 15) faltou.push(`${w} ${t.nome}: tela quase vazia (${linhas.length} elementos)`);
        caixas[`${w}|${t.nome}`] = linhas;
        if (MODO === "fotos") {
          for (const tema of ["light", "dark"]) { await aplicarTema(page, tema); await assentar(page); await page.screenshot({ path: `${DEST}/${w}-${t.nome}-${tema}.png` }); }
          await aplicarTema(page, "light");
          for (const p of await medirLayout(page)) problemas.push(`${w} ${t.nome}: ${p}`);
          if (w < 600) {
            await page.evaluate(() => { const m = [...document.querySelectorAll<HTMLElement>("body *")].map((el) => [el, parseFloat(getComputedStyle(el).fontSize)] as const); for (const [el, px] of m) el.style.fontSize = `${px * 2}px`; });
            await assentar(page); await page.screenshot({ path: `${DEST}/${w}-${t.nome}-200.png` });
            const sobra = await rolagemLateral(page); if (sobra > 1) problemas.push(`${w} ${t.nome}: com letra a 200 %, rolagem lateral de ${sobra}px`);
          }
        }
      } catch (e) { faltou.push(`${w} ${t.nome} (${rota}): ${String(e).replace(/\u001b\[[0-9;]*m/g, "").split("\n").slice(0, 3).join(" ").slice(0, 260)}`); await page.screenshot({ path: `${DEST}/${w}-${t.nome}-ERRO.png` }).catch(() => undefined); }
    }
  }
  writeFileSync(`${DEST}/${perfil}.json`, JSON.stringify({ perfil, caixas, problemas, faltou, esperadas: LARGURAS[perfil].length * TELAS.length }));
  expect(faltou, "telas que não abriram").toEqual([]);
});

