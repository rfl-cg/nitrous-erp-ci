import { mkdirSync, writeFileSync } from "node:fs";
import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { aplicarTema, medirLayout, rolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// Gerado por ~/nitrous-cache/bin/telas.sh: não vai para nenhum ramo. Modo «caixas» mede cada elemento; modo «fotos» grava as imagens.
const MODO = "caixas" as "caixas" | "fotos";
const TELAS = [{"nome": "lista-cliente", "rota": "/cadastros/clientes", "abrir": []}, {"nome": "marcados-cliente", "rota": "/cadastros/clientes?marcar=1", "abrir": []}, {"nome": "ficha-cliente", "rota": "/cadastros/clientes/{cliente}", "abrir": []}, {"nome": "eventos-cliente", "rota": "/cadastros/clientes/{cliente}", "abrir": ["Eventos"]}, {"nome": "anexos-cliente", "rota": "/cadastros/clientes/{cliente}", "abrir": ["Anexos"]}, {"nome": "detalhes-cliente", "rota": "/cadastros/clientes/{cliente}", "abrir": ["Detalhes"]}, {"nome": "privacidade-cliente", "rota": "/cadastros/clientes/{cliente}", "abrir": ["Privacidade"]}, {"nome": "novo-cliente", "rota": "/cadastros/clientes/novo", "abrir": []}, {"nome": "completo-cliente", "rota": "/cadastros/clientes/novo?completo=1", "abrir": []}, {"nome": "editar-cliente", "rota": "/cadastros/clientes/{cliente}/editar", "abrir": []}, {"nome": "lista-fornecedor", "rota": "/cadastros/fornecedores", "abrir": []}, {"nome": "marcados-fornecedor", "rota": "/cadastros/fornecedores?marcar=1", "abrir": []}, {"nome": "ficha-fornecedor", "rota": "/cadastros/fornecedores/{fornecedor}", "abrir": []}, {"nome": "eventos-fornecedor", "rota": "/cadastros/fornecedores/{fornecedor}", "abrir": ["Eventos"]}, {"nome": "anexos-fornecedor", "rota": "/cadastros/fornecedores/{fornecedor}", "abrir": ["Anexos"]}, {"nome": "detalhes-fornecedor", "rota": "/cadastros/fornecedores/{fornecedor}", "abrir": ["Detalhes"]}, {"nome": "privacidade-fornecedor", "rota": "/cadastros/fornecedores/{fornecedor}", "abrir": ["Privacidade"]}, {"nome": "novo-fornecedor", "rota": "/cadastros/fornecedores/novo", "abrir": []}, {"nome": "completo-fornecedor", "rota": "/cadastros/fornecedores/novo?completo=1", "abrir": []}, {"nome": "editar-fornecedor", "rota": "/cadastros/fornecedores/{fornecedor}/editar", "abrir": []}, {"nome": "lista-transportadora", "rota": "/cadastros/transportadoras", "abrir": []}, {"nome": "marcados-transportadora", "rota": "/cadastros/transportadoras?marcar=1", "abrir": []}, {"nome": "ficha-transportadora", "rota": "/cadastros/transportadoras/{transportadora}", "abrir": []}, {"nome": "eventos-transportadora", "rota": "/cadastros/transportadoras/{transportadora}", "abrir": ["Eventos"]}, {"nome": "anexos-transportadora", "rota": "/cadastros/transportadoras/{transportadora}", "abrir": ["Anexos"]}, {"nome": "detalhes-transportadora", "rota": "/cadastros/transportadoras/{transportadora}", "abrir": ["Detalhes"]}, {"nome": "privacidade-transportadora", "rota": "/cadastros/transportadoras/{transportadora}", "abrir": ["Privacidade"]}, {"nome": "novo-transportadora", "rota": "/cadastros/transportadoras/novo", "abrir": []}, {"nome": "completo-transportadora", "rota": "/cadastros/transportadoras/novo?completo=1", "abrir": []}, {"nome": "editar-transportadora", "rota": "/cadastros/transportadoras/{transportadora}/editar", "abrir": []}, {"nome": "fidelidade", "rota": "/cadastros/clientes/{cliente}", "abrir": ["Fidelidade"]}, {"nome": "linha", "rota": "/cadastros/clientes/{cliente}", "abrir": ["Linha do tempo"]}, {"nome": "desempenho", "rota": "/cadastros/fornecedores/{fornecedor}", "abrir": ["Desempenho"]}, {"nome": "ficha-credito", "rota": "/cadastros/clientes/{credito}", "abrir": []}, {"nome": "cliente360", "rota": "/vendas/crm-campo", "abrir": ["crm-ver-cliente"]}, {"nome": "sugestao", "rota": "/cadastros/clientes/{cliente}/editar?sugerir=1", "abrir": []}] as { nome: string; rota: string; abrir: string[] }[];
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
  const preparo = async () => { const dia = (mais: number) => Intl.DateTimeFormat("en-CA", { timeZone: "America/Sao_Paulo" }).format(new Date(Date.now() + mais * 86_400_000)); // data-real: a parada é de hoje e o vencido é medido pelo dia do servidor
const situacao = (await post("/situacoes-pedido/venda", { nome: "Entregue", cor: "azul", lanca_estoque: true, lanca_financeiro: true })).id;
const forma = ((await get("/formas-pagamento")) as { id: string; nome: string }[]).find((f) => /boleto/i.test(f.nome))!.id;
ids.credito = (await post("/clientes", { tipo_pessoa: "PF", nome: "Maria das Graças Oliveira Comércio Varejista de Utilidades Domésticas e Presentes", celular: "27999995678", limite_credito: "1000000.00", enderecos: endereco })).id;
const vender = (data: string, valor: string, vencimento: string) => post("/vendas", { cliente_id: ids.credito, data, situacao_id: situacao, itens: [{ item_id: ids.produto, quantidade: "1", valor_unit: valor }], parcelas: [{ vencimento, valor, forma_id: forma }] });
await vender(dia(-60), "123456.78", dia(-30));
await vender(dia(0), "200000.00", dia(30));
const matriz = (await post("/clientes", { tipo_pessoa: "PF", nome: "Rede Bom Preço Matriz", limite_credito: "5000.00" })).id;
ids.filial = (await post("/clientes", { tipo_pessoa: "PF", nome: "Rede Bom Preço Filial Praia do Canto", matriz_id: matriz })).id;
const vendedor = (await get("/auth/me")).funcionario_id;
await post("/rotas-visita", { vendedor_id: vendedor, data: dia(0), nome: "Centro", paradas: [{ cliente_id: ids.credito }, { cliente_id: ids.cliente }] });
// o roteiro genérico só toca em botão, link, aba e testid: a caixa de marcar tudo e a lista de sugestões são abertas pela própria página
await page.addInitScript(() => {
  const busca = location.search;
  if (!busca.includes("marcar") && !busca.includes("sugerir")) return;
  const t = setInterval(() => {
    if (busca.includes("marcar")) {
      const tudo = document.querySelector<HTMLInputElement>('input[aria-label="Selecionar todos"]');
      if (!tudo || !document.querySelector('tbody input[type="checkbox"]')) return;
      tudo.click();
    } else {
      const email = document.querySelector<HTMLInputElement>('input[type="email"], input[inputmode="email"]');
      if (!email) return;
      email.focus();
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(email, "ana@");
      email.dispatchEvent(new Event("input", { bubbles: true }));
    }
    clearInterval(t);
  }, 200);
});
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

