import { mkdirSync, writeFileSync } from "node:fs";
import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { aplicarTema, medirLayout, rolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// Gerado por ~/nitrous-cache/bin/telas.sh: não vai para nenhum ramo. Modo «caixas» mede cada elemento; modo «fotos» grava as imagens.
const MODO = "caixas" as "caixas" | "fotos";
const TELAS = [{"nome": "devolucoes", "rota": "/vendas/devolucoes", "abrir": []}, {"nome": "devolucao_nova", "rota": "/vendas/devolucoes/nova", "abrir": []}, {"nome": "devolucao_itens", "rota": "/vendas/devolucoes/nova?venda=1", "abrir": []}, {"nome": "comissoes", "rota": "/vendas/comissoes", "abrir": []}, {"nome": "fechamentos", "rota": "/vendas/comissoes/fechamentos", "abrir": []}, {"nome": "metas", "rota": "/vendas/auxiliares?aba=metas", "abrir": []}, {"nome": "vales", "rota": "/vendas/vale-compras", "abrir": []}, {"nome": "garantia", "rota": "/vendas/garantia", "abrir": []}, {"nome": "flex", "rota": "/vendas/flex", "abrir": []}, {"nome": "canais_pedidos", "rota": "/canais/pedidos", "abrir": []}, {"nome": "canais_etiquetas", "rota": "/canais/etiquetas", "abrir": []}, {"nome": "canais_perguntas", "rota": "/canais/perguntas", "abrir": []}, {"nome": "conversas", "rota": "/vendas/conversas", "abrir": []}, {"nome": "conversa", "rota": "/vendas/conversas", "abrir": ["conversa-item"]}] as { nome: string; rota: string; abrir: string[] }[];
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
  const preparo = async () => { const tenta = async (nome: string, f: () => Promise<unknown>) => { try { await f(); } catch (e) { console.log(`preparo ${nome}: ${String(e).slice(0, 200)}`); } };
const vendedor = (await post("/funcionarios", { nome: "Aleksandra Wiśniewska-Kowalczyk Representações", lojas: [loja], acesso: { permitir: false }, comissao_pct: "3.5" })).id;
await tenta("venda e devolução", async () => {
  const venda = await post("/vendas", { cliente_id: ids.cliente, vendedor_id: vendedor, data: "2026-12-15", itens: [{ item_id: ids.produto, quantidade: "20" }] });
  for (const conta of (await get(`/financeiro/contas-a-receber?origem=venda&origem_id=${venda.id}`)).items) await post(`/financeiro/contas-a-receber/${conta.id}/baixas`, {});
  const dv = await get(`/devolucoes/venda?numero=${venda.numero_venda}`);
  await post("/devolucoes", { pedido_id: venda.id, tipo: "devolucao", destino: "vale", itens: [{ ordem: dv.itens?.[0]?.ordem ?? 1, quantidade: "2" }] });
});
await tenta("vale", () => post("/vales-compra", { cliente_id: ids.cliente, valor: "1234567.89", observacao: "Vale de valor alto" }));
await tenta("meta", () => post("/metas-venda", { loja_id: loja, mes: new Date().toISOString().slice(0, 7), valor: "1234567.89" })); // data-real: a tela de metas abre no mês corrente
await tenta("fechamento", () => post("/vendas/comissoes/fechamento", { de: "2026-12-01", ate: "2026-12-20", vendedor_ids: [vendedor] }));
await tenta("canal de mensagem", () => api.put("/canais-mensagem/whatsapp", { provedor: "fake", ativo: true, remetente: "5575900000000" }));
await tenta("conversa", () => post("/teste/mensageria/entrada", { contato: "(75) 99999-0201", texto: "Bom dia, tem arroz de 5 kg? Preciso de vinte pacotes para entregar ainda nesta semana na loja da praça." }));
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

