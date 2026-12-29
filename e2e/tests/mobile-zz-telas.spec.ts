import { mkdirSync, writeFileSync } from "node:fs";
import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { aplicarTema, medirLayout, rolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// Gerado por ~/nitrous-cache/bin/telas.sh: não vai para nenhum ramo. Modo «caixas» mede cada elemento; modo «fotos» grava as imagens.
const MODO = "fotos" as "caixas" | "fotos";
const TELAS = [{"nome": "nfe", "rota": "/fiscal/nfe", "abrir": []}, {"nome": "rejeitada", "rota": "/fiscal/nfe/{rejeitada}", "abrir": []}, {"nome": "corrigir", "rota": "/fiscal/nfe/{rejeitada}", "abrir": ["corrigir-nota"]}, {"nome": "emitir", "rota": "/fiscal/nfe/{rascunho}", "abrir": ["emitir-nota"]}, {"nome": "cancelar", "rota": "/fiscal/nfe/{nota}", "abrir": ["menu-editar", "cancelar-nota"]}, {"nome": "carta", "rota": "/fiscal/nfe/{nota}", "abrir": ["menu-editar", "carta-correcao"]}, {"nome": "inutilizar", "rota": "/fiscal/nfe", "abrir": ["Mais ações", "abrir-inutilizar"]}, {"nome": "form", "rota": "/fiscal/nfe/{rascunho}/editar", "abrir": []}, {"nome": "compras", "rota": "/fiscal/notas-compras", "abrir": []}, {"nome": "compra", "rota": "/fiscal/notas-compras", "abrir": ["linha-nota-compra"]}, {"nome": "importar", "rota": "/fiscal/importar-xml", "abrir": []}] as { nome: string; rota: string; abrir: string[] }[];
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
  const preparo = async () => { const { configFiscal, CNPJ_LOJA, INFO_NFE_SIMPLES } = await import("./helpers/nfse");
const { destinatarioFiscal } = await import("./helpers/destinatario");
const { xmlNota } = await import("./helpers/nfe-xml");
const { SENHA } = await import("./helpers/empresa");
const { hoje } = await import("./datas");
await api.put("/fiscal/config", configFiscal("Empresa Telas Ltda", "Empresa Telas", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES }));
const un = (await get("/unidades")).find((u: { sigla: string }) => u.sigla === "UN").id;
const item = (await post("/produtos", { nome: "Arroz tipo 1 pacote de 5 kg com descrição comercial comprida", ncm: "10063021", origem: 0, unidade_id: un, custo: "10,00", valor_venda: "20,00", lojas: [{ loja_id: loja, atual: "500" }] })).id;
const natureza = (await get("/fiscal/naturezas?per_page=100")).items.find((n: { nome: string }) => n.nome === "Venda de mercadoria").id;
const nota = async (nome: string, valor: string, emitir: boolean) => {
  const n = await post("/fiscal/nfe", { natureza_id: natureza, destinatario: destinatarioFiscal(nome), itens: [{ item_id: item, quantidade: "3", valor_unit: valor }] });
  if (emitir) await post(`/fiscal/nfe/${n.id}/emitir`, {});
  return n.id as string;
};
ids.nota = await nota("Mercado Serra Autorizado Ltda", "20,00", true);
await nota("Comercial de Alimentos e Bebidas Nossa Senhora da Conceição Aparecida do Vale do Paraíba Ltda", "98765,43", true);
ids.rejeitada = await nota("SIMULAR REJEICAO Ltda", "20,00", true);
ids.rascunho = await nota("Padaria Central Ltda", "20,00", false);
const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
for (const [numero, nome] of [[7001, "Alfa Distribuidora Ltda"], [7002, "Cooperativa dos Produtores Rurais e Distribuidores de Alimentos do Espírito Santo"]] as const) {
  const r = await page.request.post("/v1/fiscal/notas-compras/importar-xml", { headers, multipart: { arquivos: { name: `${numero}.xml`, mimeType: "text/xml", buffer: Buffer.from(xmlNota("22333444000181", nome, CNPJ_LOJA, "Empresa Telas Ltda", numero, { dia: hoje() })) } } }); // data-real: as notas emitidas levam a hora do envio e o XML cai no mesmo mês
  expect(r.ok(), await r.text()).toBeTruthy();
}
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

