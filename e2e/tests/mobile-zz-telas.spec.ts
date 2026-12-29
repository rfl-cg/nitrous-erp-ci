import { mkdirSync, writeFileSync } from "node:fs";
import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { aplicarTema, medirLayout, rolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// Gerado por ~/nitrous-cache/bin/telas.sh: não vai para nenhum ramo. Modo «caixas» mede cada elemento; modo «fotos» grava as imagens.
const MODO = "caixas" as "caixas" | "fotos";
const TELAS = [{"nome": "fixas", "rota": "/financeiro/contas-fixas", "abrir": []}, {"nome": "cheques", "rota": "/financeiro/cheques", "abrir": []}, {"nome": "cartoes", "rota": "/financeiro/cartoes", "abrir": []}, {"nome": "fatura", "rota": "/financeiro/cartoes", "abrir": ["abrir-fatura"]}, {"nome": "credito", "rota": "/financeiro/credito-cliente", "abrir": []}, {"nome": "adiantamentos", "rota": "/financeiro/adiantamentos", "abrir": []}, {"nome": "transferencia", "rota": "/financeiro/transferencia", "abrir": []}, {"nome": "contas", "rota": "/financeiro/auxiliares", "abrir": []}, {"nome": "situacoes", "rota": "/financeiro/auxiliares?aba=situacoes", "abrir": []}, {"nome": "config", "rota": "/financeiro/auxiliares?aba=config", "abrir": []}] as { nome: string; rota: string; abrir: string[] }[];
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
  const preparo = async () => { const { contaBancaria, planoDeContas, formaDePagamento } = await import("./helpers/financeiro-api");
const conta = await contaBancaria(api);
const despesa = await planoDeContas(api, "despesa"), receita = await planoDeContas(api, "receita");
const forma = await formaDePagamento(api, "boleto");
const { DIA_FISCAL: dia, somarDias } = await import("./datas");
const depois = somarDias(dia, 20);
await api.put(`/financeiro/contas-bancarias/${conta}`, { nome: "Conta movimento", banco: "001", saldo_inicial: "12.500,00", pix_tipo: "email", pix_chave: "financeiro.tesouraria@nitrous.test" });
const conta2 = (await post("/financeiro/contas-bancarias", { nome: "Reserva de capital de giro", banco: "341", saldo_inicial: "4.200,00" })).id;
for (const [descricao, valor] of [["Aluguel do galpão", "3.250,00"], ["Assinatura do sistema de segurança e monitoramento remoto da loja matriz", "189,90"]])
  await post("/financeiro/contas-fixas", { descricao, valor, pessoa_id: ids.fornecedor, plano_conta_id: despesa, forma_pagamento_id: forma, conta_bancaria_id: conta, intervalo: 1, unidade: "mes", proximo_vencimento: depois, gerar_dias_antes: 5, repeticao: "sempre", gerar_agora: false });
const cartao = (await post("/financeiro/cartoes", { nome: "Visa Empresa", dia_fechamento: 10, dia_vencimento: 20, limite: "15.000,00", conta_pagamento_id: conta, ativo: true })).id;
await post(`/financeiro/cartoes/${cartao}/itens`, { data: dia, descricao: "Material de escritório", valor: "300,00", plano_conta_id: despesa });
await post(`/financeiro/cartoes/${cartao}/itens`, { data: dia, descricao: "Equipamento de informática para o setor administrativo", valor: "4.800,00", plano_conta_id: despesa, parcelas: 6 });
await post("/financeiro/creditos-cliente", { cliente_id: ids.cliente, valor: "250,00", data: dia, conta_bancaria_id: conta, forma_pagamento_id: forma });
await post("/financeiro/adiantamentos", { fornecedor_id: ids.fornecedor, valor: "800,00", data: dia, conta_bancaria_id: conta, forma_pagamento_id: forma });
await post("/financeiro/transferencias", { conta_origem_id: conta, conta_destino_id: conta2, valor: "1.000,00", forma_pagamento_id: await formaDePagamento(api, "dinheiro"), vencimento: dia, competencia: dia.slice(0, 7) + "-01", descricao: "Reforço da reserva" });
const receber = await post("/financeiro/contas-a-receber", { competencia: dia.slice(0, 7) + "-01", forma_pagamento_id: forma, conta_bancaria_id: conta, vencimento: depois, descricao: "Venda a prazo", valor: "1.000,00", pessoa_id: ids.cliente, plano_conta_id: receita });
await post("/financeiro/cheques", { cliente_id: ids.cliente, lancamento_id: receber.id, numero: "000123", banco: "341", agencia: "0712", conta: "45678-9", emitente: "Ana Souza Mercearia", valor: "400,00", bom_para: depois });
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

