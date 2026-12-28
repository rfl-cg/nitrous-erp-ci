import { mkdirSync, writeFileSync } from "node:fs";
import { expect, test } from "@playwright/test";
import { hoje, somarDias } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar, SENHA } from "./helpers/empresa";
import { assentar, painelPronto, semEsqueleto } from "./helpers/esperas";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";

// TEMPORÁRIO (CEL-03): despeja as caixas das telas tocadas no computador e no tablet, para comparar com a base do lote.
// data-real-arquivo: comparação de caixas entre a base do lote e o pacote CEL-03 no mesmo dia
// toque:ok comparação de caixas por largura de computador (1920, 1366) e tablet (1180, 1024, 820)

const LARGURAS: Record<string, [number, number][]> = {
  desktop: [[1920, 1080], [1366, 768]],
  "tablet-paisagem": [[1180, 820]],
  "tablet-1024": [[1024, 768]],
  "tablet-retrato": [[820, 1180]],
};
const DIA = hoje();

test("caixas", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo * 3);
  const larguras = LARGURAS[info.project.name];
  test.skip(!larguras, "celular não entra");

  const api = await empresaPorApi(request, { prefixo: "cel03cx", empresa: "Caixas CEL03", nome: "Admin Caixas", base }, info);
  const conta = await contaBancaria(api);
  const forma = await formaDePagamento(api, "boleto");
  const pessoa = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Mercearia Caixa Um" })).id as string;
  for (const [tela, venc, valor] of [["receber", "2099-01-10", "50,00"], ["receber", "2026-01-10", "1234567,89"], ["pagar", "2026-01-10", "860,00"]] as const)
    await api.post(`/financeiro/contas-a-${tela}`, {
      descricao: `Conta ${valor}`, competencia: venc, vencimento: venc, valor, forma_pagamento_id: forma, conta_bancaria_id: conta,
      plano_conta_id: await planoDeContas(api, tela === "receber" ? "receita" : "despesa"), ...(tela === "receber" ? { pessoa_id: pessoa } : {}),
    });
  const loja = (await api.get("/lojas"))[0].id as string;
  const grupo = (await api.post("/grupos-acesso", {
    nome: "Vendedor Caixas",
    permissoes: ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver", "rotas.visitar", "agenda.ver", "agenda.editar"],
  })).id as string;
  const email = `vend.${api.email}`;
  const vendedor = (await api.post("/funcionarios", { nome: "Hugo Vendedor", email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } })).id as string;
  const clientes: string[] = [];
  for (const [i, nome] of ["Mercearia Aurora", "Padaria Bom Dia"].entries())
    clientes.push((await api.post("/clientes", {
      tipo_pessoa: "PF", nome, vendedor_id: vendedor, celular: "(75) 99999-0002",
      enderecos: [{ principal: true, logradouro: `Rua Hoje ${i + 1}`, numero: "10", bairro: "Centro", cidade: "Salvador", uf: "BA" }],
    })).id as string);
  await api.post("/rotas-visita", { vendedor_id: vendedor, data: DIA, nome: "Centro", paradas: clientes.map((cliente_id) => ({ cliente_id })) });
  const lv = await request.post(`${base}/v1/auth/login`, { data: { email, senha: SENHA } });
  const hv = { Authorization: `Bearer ${((await lv.json()) as { access_token: string }).access_token}` };
  for (const [tipo, titulo, dia] of [["tarefa", "Conferir expositor", DIA], ["tarefa", "Enviar tabela", somarDias(DIA, -2)], ["retorno", "Ligar para o comprador", DIA]] as const)
    await request.post(`${base}/v1/agenda/itens`, { headers: hv, data: { tipo, titulo, dia_todo: true, inicio: `${dia}T00:00:00-03:00`, ...(tipo === "retorno" ? { pessoa_id: clientes[0] } : {}) } });

  mkdirSync("test-results/telas", { recursive: true });
  const porLargura = new Map<number, string[]>();

  const despejar = async (w: number, nome: string, url: string, modo: "painel" | "lista" | "hoje") => {
    await page.goto(url);
    if (modo === "painel") {
      await painelPronto(page);
      await expect(page.locator("[data-contando]")).toHaveCount(0);
    } else if (modo === "hoje") {
      await expect(page.getByTestId("hoje-parada").first()).toBeVisible();
    } else {
      await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    }
    await semEsqueleto(page);
    await expect(page.locator(".spinner:visible")).toHaveCount(0);
    await page.evaluate(() => document.fonts.ready);
    await assentar(page);
    const linhas = await page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>("body *")]
        .filter((el) => el.getClientRects().length && !el.closest("svg svg, [role=status]"))
        .map((el) => {
          const r = el.getBoundingClientRect();
          const cls = typeof el.className === "string" ? el.className.trim().replace(/\s+/g, ".") : "";
          return `${el.tagName.toLowerCase()}.${cls}|${Math.round(r.x)}|${Math.round(r.y)}|${Math.round(r.width)}|${Math.round(r.height)}`;
        }),
    );
    const destino = porLargura.get(w) ?? [];
    for (let i = 0; i < linhas.length; i++) destino.push(`CX|${w}|${nome}|${i}|${linhas[i]}`);
    porLargura.set(w, destino);
  };

  for (const [quem, mail, telas] of [
    ["dono", api.email, [
      ["inicio", "/", "painel"],
      ["painel", "/painel", "painel"],
      ["vendas", "/vendas", "lista"],
      ["receber", "/financeiro/contas-a-receber", "lista"],
      ["pagar", "/financeiro/contas-a-pagar", "lista"],
      ["notas", "/fiscal/nfe", "lista"],
      ["produtos", "/itens/produtos", "lista"],
    ]],
    ["vendedor", email, [["hoje", "/campo/hoje", "hoje"]]],
  ] as const) {
    await entrar(page, mail, { exato: true, aguardarSaida: true });
    for (const [w, h] of larguras!) {
      await page.setViewportSize({ width: w, height: h });
      for (const [nome, url, modo] of telas) await despejar(w, `${quem}-${nome}`, url, modo);
    }
  }

  for (const [w, linhas] of porLargura) {
    writeFileSync(`test-results/telas/caixas-${w}.txt`, `${linhas.join("\n")}\n`);
    console.log(`CAIXAS ${w}: ${linhas.length} elementos`);
  }
});
