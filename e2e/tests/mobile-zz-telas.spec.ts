import { mkdirSync, writeFileSync } from "node:fs";
import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { aplicarTema, medirLayout, rolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// Gerado por ~/nitrous-cache/bin/telas.sh: não vai para nenhum ramo. Modo «caixas» mede cada elemento; modo «fotos» grava as imagens.
const MODO = "fotos" as "caixas" | "fotos";
const TELAS = [{"nome": "boletos", "rota": "/financeiro/boletos", "abrir": []}, {"nome": "boleto-detalhe", "rota": "/financeiro/boletos", "abrir": ["linha-boleto"]}, {"nome": "boleto-gerar", "rota": "/financeiro/boletos", "abrir": ["Mais ações", "Gerar boletos"]}, {"nome": "remessa", "rota": "/financeiro/boletos/remessa", "abrir": []}, {"nome": "retorno", "rota": "/financeiro/boletos/retorno", "abrir": []}, {"nome": "fluxo", "rota": "/financeiro/fluxo-de-caixa", "abrir": []}, {"nome": "dre", "rota": "/financeiro/dre", "abrir": []}, {"nome": "orcamento", "rota": "/financeiro/orcamento", "abrir": []}, {"nome": "orcamento-editar", "rota": "/financeiro/orcamento", "abrir": ["orc-linha-1.1.1"]}] as { nome: string; rota: string; abrir: string[] }[];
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
const emp = await get(`/lojas/${loja}/empresa`);
await api.put(`/lojas/${loja}/empresa`, { ...emp, cnpj: "11222333000181" });
const conta = await contaBancaria(api);
const forma = await formaDePagamento(api, "boleto");
const planoRec = await planoDeContas(api, "receita");
const planoDesp = await planoDeContas(api, "despesa");
const planoTrib = await planoDeContas(api, "tributos");

await api.put(`/financeiro/contas-bancarias/${conta}`, { nome: "Banco do Brasil PJ", banco: "Banco do Brasil", agencia: "1234-5", conta: "12345-6", saldo_inicial: "5.000,00" });
await api.put(`/financeiro/formas-pagamento/${forma}`, { nome: "Boleto Banco do Brasil", tipo: "boleto", conta_bancaria_id: conta, emite_boleto: true });
await api.put(`/financeiro/formas-pagamento/${forma}/boleto`, { conta_bancaria_id: conta, banco: "001", formato: "cnab240", carteira: "17", variacao: "019", convenio: "1234567", especie: "DM", dias_protesto: 5 });

const fxIni = (await get("/financeiro/fluxo-de-caixa")) as { de: string };
const ym = fxIni.de.slice(0, 7);
const comp = `${ym}-01`;
const anoAtual = Number(ym.slice(0, 4));
const mesAtual = Number(ym.slice(5, 7));

const baseFin = { competencia: comp, forma_pagamento_id: forma, conta_bancaria_id: conta };
const r1 = await post("/financeiro/contas-a-receber", { ...baseFin, descricao: "Pedido Ana Souza 101", valor: "1.850,00", vencimento: `${ym}-05`, pessoa_id: ids.cliente, plano_conta_id: planoRec });
const r2 = await post("/financeiro/contas-a-receber", { ...baseFin, descricao: "Pedido Ana Souza 102", valor: "2.420,50", vencimento: `${ym}-18`, pessoa_id: ids.cliente, plano_conta_id: planoRec });
await post("/financeiro/contas-a-receber", { ...baseFin, descricao: "Pedido Elegível 103", valor: "640,00", vencimento: `${ym}-25`, pessoa_id: ids.cliente, plano_conta_id: planoRec });
await post("/financeiro/contas-a-receber", { ...baseFin, descricao: "Venda liquidada 104", valor: "3.200,00", vencimento: `${ym}-08`, pago: true, data_pagamento: `${ym}-08`, pessoa_id: ids.cliente, plano_conta_id: planoRec });
await post("/financeiro/contas-a-pagar", { ...baseFin, descricao: "Aluguel da loja", valor: "1.200,00", vencimento: `${ym}-10`, pago: true, data_pagamento: `${ym}-10`, plano_conta_id: planoDesp });
await post("/financeiro/contas-a-pagar", { ...baseFin, descricao: "Impostos mensais", valor: "480,00", vencimento: `${ym}-20`, plano_conta_id: planoTrib });

await post("/financeiro/boletos", { lancamento_ids: [r1.id, r2.id] });

const mesesAluguel = Array(12).fill(0);
mesesAluguel[mesAtual - 1] = 150000;
await api.put("/financeiro/orcamento-despesas", { ano: anoAtual, categoria_id: planoDesp, acao: "avisar", meses_centavos: mesesAluguel });
const mesesTrib = Array(12).fill(0);
mesesTrib[mesAtual - 1] = 60000;
await api.put("/financeiro/orcamento-despesas", { ano: anoAtual, categoria_id: planoTrib, acao: "parar", meses_centavos: mesesTrib });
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

