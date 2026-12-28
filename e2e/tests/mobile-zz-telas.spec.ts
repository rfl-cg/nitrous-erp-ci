import { mkdirSync, writeFileSync } from "node:fs";
import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { aplicarTema, medirLayout, rolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// Gerado por ~/nitrous-cache/bin/telas.sh: não vai para nenhum ramo. Modo «caixas» mede cada elemento; modo «fotos» grava as imagens.
const MODO = "fotos" as "caixas" | "fotos";
const TELAS = [{"nome": "compra", "rota": "/estoque/compras-produtos?compra={compra}", "abrir": []}] as { nome: string; rota: string; abrir: string[] }[];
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
  const preparo = async () => {   const { DIA_FISCAL: dia, MEIO_DIA_FISCAL } = await import("./datas");
  const { escolherOpcaoToque } = await import("./helpers/campos");
  const lote = (await post("/produtos", { nome: "LIMPADOR MULTIUSO 1L", custo: "8,00", lojas: [{ loja_id: loja, atual: "0" }], controle_lote: { ativo: true, alerta_dias: 30, saida: "fefo", vencido: "bloquear", validade_obrigatoria: true } })).id;
  const f1 = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Atacado Distribuidor Internacional de Materiais e Alimentos Ltda", documento: "04221987000125", email: "alfa@nitrous.test" })).id;
  const f2 = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Atacado Beta", documento: "11444777000161", email: "beta@nitrous.test" })).id;
  await post("/produtos", { nome: "Óleo de soja 900 ml", custo: "6,50", fornecedores: [{ fornecedor_id: f1, preco: "6,50" }], lojas: [{ loja_id: loja, minimo: "20", maximo: "200", atual: "3" }] });
  await post("/produtos", { nome: "Açúcar cristal 1 kg", custo: "4,00", fornecedores: [{ fornecedor_id: f2, preco: "4,00" }], lojas: [{ loja_id: loja, minimo: "30", maximo: "90", atual: "1" }] });
  const sits = await get("/situacoes-compra");
  const comEntrada = sits.find((s: { lancamento: string }) => s.lancamento === "estoque" || s.lancamento === "estoque_financeiro");
  const compra = (await post("/compras-produtos", { fornecedor_id: f1, data_emissao: dia, situacao_id: comEntrada.id, itens: [{ item_id: ids.produto, quantidade: "1250", custo_unit: "1234,56" }] })).id as string;
  ids.compra = compra;
  const nova = async (fornecedores: { fornecedor_id: string; email: string }[]) => post("/cotacoes", { data: dia, fornecedores, itens: [{ item_id: ids.produto, quantidade: "10" }, { item_id: lote, quantidade: "20" }] });
  const enviada = (await nova([{ fornecedor_id: f2, email: "beta@nitrous.test" }])).id as string;
  await post(`/cotacoes/${enviada}/enviar`, {});
  const comRespostas = await nova([{ fornecedor_id: f1, email: "alfa@nitrous.test" }, { fornecedor_id: f2, email: "beta@nitrous.test" }]);
  const det = await get(`/cotacoes/${comRespostas.id}`);
  for (const [k, f] of (det.fornecedores as { link: string }[]).entries()) {
    const token = String(f.link).split("/").pop();
    const r = await page.request.put(`/v1/publico/cotacoes/${token}`, { data: { frete: k ? "0" : "91,23", itens: det.itens.map((it: { id: string }, n: number) => ({ id: it.id, valor_unit: k === n ? "11,00" : "1234,50" })) } });
    expect(r.ok(), await r.text()).toBeTruthy();
  }
  // nfe:ok nota com um item sem cadastro e um com controle de lote, só para as fotos
  const nfe = `<?xml version="1.0" encoding="UTF-8"?>
<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe29261104221987000125550010000771031000771031" versao="4.00">
<ide><nNF>77103</nNF><dhEmi>${dia}T10:00:00-03:00</dhEmi></ide>
<emit><CNPJ>04221987000125</CNPJ><xNome>DISTRIBUIDORA CELULAR LTDA</xNome><IE>203887769</IE></emit>
<det nItem="1"><prod><cProd>CEL-01</cProd><cEAN>SEM GTIN</cEAN><xProd>CAIXA ORGANIZADORA 50L TRANSPARENTE COM TAMPA E TRAVAS LATERAIS</xProd><NCM>39249000</NCM><uCom>CX</uCom><qCom>3.0000</qCom><vUnCom>40.0000</vUnCom><vProd>120.00</vProd></prod><imposto></imposto></det>
<det nItem="2"><prod><cProd>CEL-02</cProd><cEAN>SEM GTIN</cEAN><xProd>LIMPADOR MULTIUSO 1L</xProd><NCM>34022000</NCM><uCom>UN</uCom><qCom>5</qCom><vUnCom>8.00</vUnCom><vProd>40.00</vProd></prod><imposto></imposto></det>
<total><ICMSTot><vFrete>0.00</vFrete><vDesc>0.00</vDesc><vNF>160.00</vNF></ICMSTot></total>
<cobr><dup><nDup>001</nDup><dVenc>${dia}</dVenc><vDup>160.00</vDup></dup></cobr>
</infNFe></NFe></nfeProc>`;

  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  mkdirSync(DEST, { recursive: true });
  const falhas: string[] = [];
  const botao = (nome: string | RegExp) => page.getByRole("button", { name: nome, exact: typeof nome === "string" }).filter({ visible: true }).first();
  const parado = async () => { await semEsqueleto(page); await page.evaluate(() => document.fonts.ready); await assentar(page); await assentar(page); };
  for (const [w, h] of LARGURAS[perfil]) {
    await page.setViewportSize({ width: w, height: h });
    const foto = async (nome: string, inteira = false) => {
      await parado();
      for (const tema of ["light", "dark"]) { await aplicarTema(page, tema as "light" | "dark"); await assentar(page); await page.screenshot({ path: `${DEST}/${w}-${nome}-${tema}.png`, fullPage: inteira }); }
      await aplicarTema(page, "light");
      await page.evaluate(() => { const m = [...document.querySelectorAll<HTMLElement>("body *")].map((el) => [el, parseFloat(getComputedStyle(el).fontSize), el.style.fontSize] as const); for (const [el, px] of m) el.style.fontSize = `${px * 2}px`; (window as unknown as { __fontes: () => void }).__fontes = () => { for (const [el, , antes] of m) el.style.fontSize = antes; }; });
      await assentar(page);
      await page.screenshot({ path: `${DEST}/${w}-${nome}-200.png`, fullPage: inteira });
      const sobra = await rolagemLateral(page);
      if (sobra > 1) falhas.push(`${w} ${nome}: com letra a 200 %, rolagem lateral de ${sobra}px`);
      await page.evaluate(() => (window as unknown as { __fontes: () => void }).__fontes());
      await assentar(page);
    };
    const fluxo = async (nome: string, passos: () => Promise<void>) => {
      try { await passos(); } catch (e) {
        falhas.push(`${w} ${nome}: ${String(e).replace(/\u001b\[[0-9;]*m/g, "").split("\n").slice(0, 4).join(" ").slice(0, 320)}`);
        await page.screenshot({ path: `${DEST}/${w}-${nome}-ERRO.png` }).catch(() => undefined);
      }
    };
    const lista = async () => { await page.goto("/estoque/compras-produtos"); await expect(page.getByTestId("linha-compra").first()).toBeVisible(); };
    await fluxo("compra", async () => {
      await lista();
      await page.getByTestId("linha-compra").first().click();
      await expect(page.getByTestId("compra-pagina-celular")).toBeVisible();
      await foto("compra", true);
    });
    await fluxo("devolucao", async () => {
      await lista();
      await page.getByTestId("linha-compra").first().click();
      await page.getByTestId("devolver-ao-fornecedor").click();
      await page.getByLabel(/Quantidade a devolver de Arroz/).fill("1250");
      await foto("devolucao");
      await page.getByRole("dialog", { name: /Devolver ao fornecedor/ }).getByRole("button", { name: "Fechar", exact: true }).click();
      await expect(botao("Sair sem salvar")).toBeVisible();
      await foto("devolucao-sair");
    });
    await fluxo("envio", async () => {
      await lista();
      await page.getByTestId("linha-compra").first().click();
      await page.getByTestId("enviar-ao-fornecedor").click();
      await expect(page.getByRole("dialog").last()).toBeVisible();
      await foto("envio");
    });
    await fluxo("filtro-compras", async () => { await lista(); await botao(/^Filtros/).click(); await foto("filtro-compras"); });
    await fluxo("sugestao", async () => {
      await lista();
      await page.getByTestId("sugestao-de-compra").click();
      await expect(page.getByRole("dialog", { name: "Sugestão de compra" }).getByRole("checkbox").first()).toBeVisible();
      await foto("sugestao");
    });
    await fluxo("selecao", async () => {
      await lista();
      await botao("Mais ações").click();
      await botao("Selecionar").click();
      await page.getByTestId("linha-compra").first().click();
      await foto("selecao");
    });
    await fluxo("filtro-cotacoes", async () => { await page.goto("/estoque/cotacoes"); await botao(/^Filtros/).click(); await foto("filtro-cotacoes"); });
    await fluxo("cotacao-nova", async () => {
      await page.goto("/estoque/cotacoes/nova");
      await botao("Continuar").click();
      await foto("cotacao-nova-etapa2-vazia");
      await escolherOpcaoToque(page, true, "Adicionar fornecedor", "Atacado", /Atacado/);
      await foto("cotacao-nova-etapa2", true);
      await botao("Continuar").click();
      await escolherOpcaoToque(page, true, "Buscar produto ou serviço", "Arroz", /Arroz/);
      await foto("cotacao-nova-etapa3", true);
      await botao("Continuar").click();
      await foto("cotacao-nova-etapa4", true);
    });
    await fluxo("cotacao-respostas", async () => {
      await page.goto(`/estoque/cotacoes/${comRespostas.id}`);
      await expect(page.getByTestId("comparativo")).toBeVisible();
      await foto("cotacao-respostas", true);
    });
    await fluxo("cotacao-reenvio", async () => {
      await page.goto(`/estoque/cotacoes/${enviada}`);
      await page.getByTestId("reenviar").click();
      await expect(page.getByRole("dialog", { name: "Reenviar a cotação aos fornecedores?" })).toBeVisible();
      await foto("cotacao-reenvio");
    });
    await fluxo("xml", async () => {
      await lista();
      await page.getByTestId("arquivo-xml").setInputFiles({ name: "fotos.xml", mimeType: "text/xml", buffer: Buffer.from(nfe) });
      await expect(page.getByTestId("compra-xml-celular")).toBeVisible();
      await foto("xml", true);
      await page.getByText("Situação, data e observações", { exact: true }).click();
      await foto("xml-recolhivel", true);
      await page.getByTestId("xml-vincular").first().click();
      await foto("xml-vinculo");
      await page.getByTestId("item-nfe-ignorar").click();
      await page.getByRole("list", { name: "Produtos vinculados" }).getByRole("button").first().click();
      await foto("xml-item");
      await page.getByRole("dialog").last().getByRole("button", { name: "Fechar", exact: true }).click();
      await page.getByLabel("Situação", { exact: true }).selectOption(comEntrada.id);
      await page.getByTestId("salvar-compra").click();
      await expect(page.getByRole("dialog", { name: /LIMPADOR MULTIUSO/ }).getByText("Informe o lote.")).toBeVisible();
      await foto("xml-erro-item");
      await page.getByRole("dialog", { name: /LIMPADOR MULTIUSO/ }).getByRole("button", { name: "Fechar", exact: true }).click();
      await foto("xml-erro-lista", true);
    });
  }
  writeFileSync(`${DEST}/falhas-${perfil}.txt`, falhas.join("\n"));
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

