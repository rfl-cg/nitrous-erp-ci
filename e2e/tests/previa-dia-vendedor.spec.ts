import { expect, request as playwrightRequest, test, type BrowserContext, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailsUnicos, entrar, SENHA } from "./helpers/empresa";
import { adicionarAoPedido, clienteDoCache, folhaPag, guardado, linhaCat } from "./helpers/pedido-passos";
import { desenharAssinatura } from "./helpers/assinatura-quadro";
import { caixaParaEntregadores } from "./helpers/entregas";
import { aplicarTema } from "./helpers/layout";
import { assentar as semAnimacao } from "./helpers/esperas";
import { TEMPO } from "./helpers/tempos";
import { hoje, somarDias } from "./datas";

// PRÉVIA (só neste branch, nunca entra no produto): anda o dia de um vendedor no Modo vendedor com uma distribuidora fictícia e
// anexa uma captura de cada passo ao relatório. O teste falha DE PROPÓSITO no fim para o relatório subir como artefato.
// toque:ok este spec abre os próprios aparelhos (390×844 e 1180×820) e roda só uma vez, no perfil do computador
// data-real-arquivo: a rota, as metas do mês e a agenda são relativas ao dia do servidor

const PWA = process.env.E2E_PWA_URL;
const BASE = { lat: -12.9714, lng: -38.5014 };
const ponto = (norte: number, leste: number) => ({ lat: BASE.lat + norte / 111200, lng: BASE.lng + leste / 108300 });
const gps = (p: { lat: number; lng: number }) => ({ latitude: p.lat + 0.00012, longitude: p.lng, accuracy: 9 });

function cnpj(base: string) {
  const dv = (d: string) => {
    const pesos = d.length === 12 ? [5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2] : [6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2];
    const resto = [...d].reduce((t, c, i) => t + Number(c) * pesos[i]!, 0) % 11;
    return resto < 2 ? 0 : 11 - resto;
  };
  const a = base + dv(base);
  return a + dv(a);
}

type Forma = "saco" | "garrafa" | "caixa" | "pote" | "rolos" | "galao";
type Prod = { nome: string; grupo: string; codigo: string; preco: number; atacado: number; custo: string; estoque: string; forma: Forma; cor: string; marca: string; linha: string; peso: string };
const PRODUTOS: Prod[] = [
  { nome: "Arroz Tipo 1 Serra Dourada 5 kg", grupo: "Mercearia", codigo: "ARZ005", preco: 27.9, atacado: 26.4, custo: "21,00", estoque: "480", forma: "saco", cor: "#d9a514", marca: "Serra Dourada", linha: "ARROZ", peso: "5 kg" },
  { nome: "Feijão Carioca Serra Dourada 1 kg", grupo: "Mercearia", codigo: "FEJ001", preco: 7.49, atacado: 6.99, custo: "5,10", estoque: "620", forma: "saco", cor: "#8a4b23", marca: "Serra Dourada", linha: "FEIJÃO", peso: "1 kg" },
  { nome: "Açúcar Cristal Doce Lar 1 kg", grupo: "Mercearia", codigo: "ACU001", preco: 4.29, atacado: 3.99, custo: "3,00", estoque: "900", forma: "saco", cor: "#2f6fb5", marca: "Doce Lar", linha: "AÇÚCAR", peso: "1 kg" },
  { nome: "Café Torrado Alvorada 500 g", grupo: "Mercearia", codigo: "CAF500", preco: 18.9, atacado: 17.5, custo: "13,40", estoque: "8", forma: "caixa", cor: "#5a2d1a", marca: "Alvorada", linha: "CAFÉ", peso: "500 g" },
  { nome: "Óleo de Soja Bom Campo 900 ml", grupo: "Mercearia", codigo: "OLE900", preco: 7.99, atacado: 7.45, custo: "5,80", estoque: "350", forma: "garrafa", cor: "#e3b21f", marca: "Bom Campo", linha: "ÓLEO", peso: "900 ml" },
  { nome: "Macarrão Espaguete Vila Nona 500 g", grupo: "Mercearia", codigo: "MAC500", preco: 4.59, atacado: 4.19, custo: "2,90", estoque: "410", forma: "caixa", cor: "#c2362b", marca: "Vila Nona", linha: "ESPAGUETE", peso: "500 g" },
  { nome: "Leite Integral Campo Verde 1 L", grupo: "Bebidas", codigo: "LEI001", preco: 5.79, atacado: 5.35, custo: "4,20", estoque: "560", forma: "caixa", cor: "#2e8b57", marca: "Campo Verde", linha: "LEITE", peso: "1 L" },
  { nome: "Suco de Uva Parreiral 1 L", grupo: "Bebidas", codigo: "SUC001", preco: 9.9, atacado: 9.2, custo: "6,70", estoque: "0", forma: "garrafa", cor: "#6b2a7a", marca: "Parreiral", linha: "SUCO UVA", peso: "1 L" },
  { nome: "Guaraná Tropical 2 L", grupo: "Bebidas", codigo: "GUA002", preco: 6.9, atacado: 6.4, custo: "4,60", estoque: "240", forma: "garrafa", cor: "#1f7a3d", marca: "Tropical", linha: "GUARANÁ", peso: "2 L" },
  { nome: "Água Mineral Fonte Clara 500 ml (12 un)", grupo: "Bebidas", codigo: "AGU012", preco: 14.9, atacado: 13.8, custo: "9,80", estoque: "130", forma: "garrafa", cor: "#1d8fb8", marca: "Fonte Clara", linha: "ÁGUA", peso: "12×500 ml" },
  { nome: "Detergente Brilho Mar 500 ml", grupo: "Limpeza", codigo: "DET500", preco: 2.39, atacado: 2.15, custo: "1,50", estoque: "1200", forma: "garrafa", cor: "#1596a8", marca: "Brilho Mar", linha: "DETERGENTE", peso: "500 ml" },
  { nome: "Água Sanitária Alvex 2 L", grupo: "Limpeza", codigo: "SAN002", preco: 6.49, atacado: 5.99, custo: "4,10", estoque: "300", forma: "galao", cor: "#2455a4", marca: "Alvex", linha: "SANITÁRIA", peso: "2 L" },
  { nome: "Sabão em Pó Lume 1,6 kg", grupo: "Limpeza", codigo: "SAB016", preco: 16.9, atacado: 15.7, custo: "11,90", estoque: "210", forma: "caixa", cor: "#e06a1b", marca: "Lume", linha: "SABÃO EM PÓ", peso: "1,6 kg" },
  { nome: "Desinfetante Lavanda Casa Nova 2 L", grupo: "Limpeza", codigo: "DES002", preco: 8.75, atacado: 8.1, custo: "5,60", estoque: "170", forma: "galao", cor: "#7d5bc2", marca: "Casa Nova", linha: "LAVANDA", peso: "2 L" },
  { nome: "Papel Higiênico Pluma 12 rolos", grupo: "Higiene", codigo: "PAP012", preco: 19.9, atacado: 18.4, custo: "14,20", estoque: "190", forma: "rolos", cor: "#3f7fbf", marca: "Pluma", linha: "PAPEL", peso: "12 rolos" },
  { nome: "Sabonete Flor de Campo 90 g", grupo: "Higiene", codigo: "SBN090", preco: 2.19, atacado: 1.99, custo: "1,30", estoque: "740", forma: "pote", cor: "#c4527a", marca: "Flor de Campo", linha: "SABONETE", peso: "90 g" },
];

/** Embalagem desenhada em HTML e fotografada pelo próprio navegador: foto simples, sem marca real. */
function htmlProduto(p: Prod) {
  const corpo: Record<Forma, string> = {
    saco: "width:300px;height:380px;border-radius:26px 26px 40px 40px;clip-path:polygon(4% 6%,96% 0,100% 100%,0 98%)",
    garrafa: "width:190px;height:410px;border-radius:80px 80px 30px 30px",
    caixa: "width:280px;height:380px;border-radius:14px",
    pote: "width:330px;height:230px;border-radius:110px",
    rolos: "width:390px;height:300px;border-radius:40px",
    galao: "width:270px;height:390px;border-radius:70px 24px 30px 30px",
  };
  const tampa = p.forma === "garrafa" || p.forma === "galao" ? `<div style="width:74px;height:40px;background:#e9e9e9;border-radius:10px 10px 0 0;margin:0 auto -4px"></div>` : "";
  return `<!doctype html><meta charset="utf-8"><body style="margin:0"><div id="p" style="width:520px;height:520px;background:#f4f2ee;display:flex;align-items:flex-end;justify-content:center;font-family:Arial,sans-serif;padding-bottom:30px;box-sizing:border-box">
  <div>${tampa}<div style="${corpo[p.forma]};background:${p.cor};display:flex;flex-direction:column;align-items:center;justify-content:center;gap:12px;box-shadow:inset -26px 0 0 rgba(0,0,0,.14),0 18px 22px -16px rgba(0,0,0,.5)">
    <div style="background:#fff;width:82%;padding:18px 6px;text-align:center;border-radius:12px">
      <div style="font-size:22px;color:#444">${p.marca}</div>
      <div style="font-size:${p.linha.length > 9 ? 25 : 36}px;font-weight:900;color:${p.cor};margin:6px 0">${p.linha}</div>
      <div style="font-size:22px;color:#444">${p.peso}</div>
    </div></div></div></div></body>`;
}

const HTML_GONDOLA = `<!doctype html><body style="margin:0;background:#d8d2c8"><div id="p" style="width:900px;height:1200px;background:#d8d2c8;padding:30px;box-sizing:border-box">
${[0, 1, 2, 3].map((n) => `<div style="height:270px;display:flex;align-items:flex-end;gap:14px;border-bottom:22px solid #8f8779;margin-bottom:6px;padding:0 10px">
${Array.from({ length: 9 }, (_, i) => `<div style="width:80px;height:${n === 2 && i > 2 && i < 6 ? 0 : 190 + ((i * 37 + n * 53) % 50)}px;background:${["#c2362b", "#d9a514", "#2f6fb5", "#2e8b57"][(n + Math.floor(i / 3)) % 4]};border-radius:14px 14px 4px 4px;box-shadow:inset -14px 0 0 rgba(0,0,0,.18)"><div style="margin:60px 8px 0;height:56px;background:#fff;border-radius:6px"></div></div>`).join("")}
</div>`).join("")}</div></body>`;

const HTML_MAPA = `<!doctype html><body style="margin:0"><svg id="p" width="256" height="256" viewBox="0 0 256 256" style="display:block;background:#eeebe4">
<rect x="14" y="14" width="96" height="64" fill="#dfe8d5"/><rect x="146" y="146" width="90" height="86" fill="#e3ded3"/>
<g stroke="#fff" stroke-width="11" fill="none"><path d="M0 96H256"/><path d="M0 208L256 176"/><path d="M128 0V256"/><path d="M40 0L70 256"/><path d="M214 0V256"/></g>
<path d="M0 132C70 120 150 160 256 120" stroke="#f6d98a" stroke-width="14" fill="none"/></svg></body>`;

/** Imagens carregadas e animações terminadas: só então a captura. */
async function assentar(p: Page) {
  await p
    .evaluate(async () => {
      await Promise.all([...document.images].filter((i) => !i.complete).map((i) => new Promise((ok) => { i.addEventListener("load", ok); i.addEventListener("error", ok); })));
      await document.fonts.ready;
    })
    .catch(() => undefined);
  await semAnimacao(p, 4_000).catch(() => undefined);
}

test("o dia do vendedor em capturas", async ({ browser, baseURL }, info) => {
  test.setTimeout(TEMPO.outro(25 * 60_000));
  const URL_APP = PWA ?? baseURL!;
  const emails = emailsUnicos("dia", info);
  const erros: string[] = [];
  const abertos: BrowserContext[] = [];
  const DIA = hoje();

  // ---------- preparo ----------
  const ger = await browser.newContext({ baseURL: URL_APP, locale: "pt-BR", timezoneId: "America/Sao_Paulo" });
  abertos.push(ger);
  const pg = await ger.newPage();
  await cadastrarEmpresa(pg, "Distribuidora Bom Sabor", emails("admin"), { nome: "Marcos Andrade", titulo: "Marcos" });
  const admin = await apiLogada(pg.request, emails("admin"), { verificarGet: true });
  const h = admin.cabecalho;
  const lojaId = (await admin.get("/lojas"))[0].id as string;
  const padrao = ((await admin.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const atacado = (await admin.post("/tabelas-preco", { nome: "Atacado (fardo fechado)", lojas: [lojaId] })).id as string;

  const desenho = await ger.newPage();
  await desenho.setViewportSize({ width: 900, height: 1200 });
  const desenhar = async (html: string) => {
    await desenho.setContent(html);
    return desenho.locator("#p").screenshot();
  };
  const grupos: Record<string, string> = {};
  for (const g of ["Mercearia", "Bebidas", "Limpeza", "Higiene"]) grupos[g] = (await admin.post("/grupos-produtos", { nome: g })).id;
  const item: Record<string, Prod & { id: string }> = {};
  for (const p of PRODUTOS) {
    const id = (await admin.post("/produtos", { nome: p.nome, codigo: p.codigo, grupo_id: grupos[p.grupo], custo: p.custo, precos: [{ tabela_id: padrao, valor: p.preco.toFixed(2) }, { tabela_id: atacado, valor: p.atacado.toFixed(2) }], lojas: [{ loja_id: lojaId, atual: p.estoque }] })).id as string;
    const f = await pg.request.post(`/v1/produtos/${id}/fotos`, { headers: h, multipart: { arquivo: { name: `${p.codigo}.png`, mimeType: "image/png", buffer: await desenhar(htmlProduto(p)) } } });
    expect(f.ok(), await f.text()).toBeTruthy();
    item[p.codigo] = { ...p, id };
  }
  const gondola = await desenhar(HTML_GONDOLA);
  const telha = await desenhar(HTML_MAPA);

  const grupoVend = (await admin.post("/grupos-acesso", { nome: "Vendedor externo", permissoes: ["rotas.visitar", "agenda.ver", "agenda.editar", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver", "cadastros.clientes.criar", "vendas.entregas.ver", "vendas.entregas.editar"] })).id as string;
  const pessoa = async (nome: string, mail: string) => (await admin.post("/funcionarios", { nome, email: mail, lojas: [lojaId], comissao_pct: "3", desconto_max_pct: "8", acesso: { permitir: true, grupo_id: grupoVend, senha: SENHA } })).id as string;
  const joana = await pessoa("Joana Ribeiro", emails("joana"));
  const pedro = await pessoa("Pedro Nunes", emails("pedro"));
  const lia = await pessoa("Lia Costa", emails("lia"));

  const CLIENTES = [
    { k: "jorge", nome: "Mercadinho São Jorge", resp: "Seu Jorge", rua: "Rua das Acácias", num: "120", bairro: "Brotas", onde: ponto(450, 120), vend: joana },
    { k: "vila", nome: "Padaria Pão da Vila", resp: "Dona Célia", rua: "Rua do Forno", num: "38", bairro: "Brotas", onde: ponto(900, 520), vend: joana },
    { k: "irmaos", nome: "Mercearia Dois Irmãos", resp: "Rui", rua: "Travessa da Paz", num: "7", bairro: "Matatu", onde: ponto(1350, 90), vend: joana },
    { k: "bela", nome: "Minimercado Bela Vista", resp: "Dona Neide", rua: "Av. do Mirante", num: "455", bairro: "Matatu", onde: ponto(1700, -380), vend: joana },
    { k: "posto", nome: "Conveniência Posto Norte", resp: "Caio", rua: "Av. Norte", num: "900", bairro: "Brotas", onde: ponto(250, -520), vend: joana },
    { k: "terra", nome: "Restaurante Sabor da Terra", resp: "Dona Ana", rua: "Rua do Sol", num: "64", bairro: "Centro", onde: ponto(-600, 250), vend: pedro },
    { k: "avenida", nome: "Empório da Avenida", resp: "Márcio", rua: "Av. Central", num: "210", bairro: "Centro", onde: ponto(-800, -100), vend: lia },
  ];
  const cli: Record<string, string> = {};
  for (const [i, c] of CLIENTES.entries()) {
    cli[c.k] = (await admin.post("/clientes", { tipo_pessoa: "PJ", nome: c.nome, razao_social: `${c.nome} Ltda`, documento: cnpj(`9900000${i + 1}0001`), responsavel: c.resp, celular: `(71) 90000-00${10 + i}`, vendedor_id: c.vend, limite_credito: c.vend === joana ? "8000.00" : "60000.00", enderecos: [{ principal: true, logradouro: c.rua, numero: c.num, bairro: c.bairro, cidade: "Salvador", uf: "BA" }] })).id;
    const r = await pg.request.put(`/v1/rotas-visita/ancoras/${cli[c.k]}`, { headers: h, data: { lat: c.onde.lat, lng: c.onde.lng } });
    expect(r.ok(), await r.text()).toBeTruthy();
  }

  const formas = (await admin.get("/formas-pagamento")) as { id: string; nome: string }[];
  const forma = (formas.find((f) => /boleto/i.test(f.nome)) ?? formas[0]!).id;
  const br = (n: number) => n.toFixed(2).replace(".", ",");
  const venda = async (dias: number, vendedor: string, cliente: string, linhas: [string, number][], vence = 15) => {
    const total = linhas.reduce((t, [k, q]) => t + Math.round(item[k]!.preco * 100) * q, 0) / 100;
    const data = somarDias(DIA, dias);
    return (await admin.post("/vendas", { cliente_id: cliente, vendedor_id: vendedor, data, prazo_entrega: DIA, itens: linhas.map(([k, q]) => ({ item_id: item[k]!.id, quantidade: String(q) })), parcelas: [{ vencimento: somarDias(DIA, vence), valor: br(total), forma_id: forma }] })).id as string;
  };
  await venda(-41, joana, cli.jorge!, [["PAP012", 6], ["SAN002", 12]], -11);
  for (const d of [-27, -20, -13]) await venda(d, joana, cli.jorge!, [["ARZ005", 12], ["FEJ001", 20], ["CAF500", 8], ["ACU001", 20], ["DET500", 24]]);
  await venda(-6, joana, cli.jorge!, [["ARZ005", 10], ["ACU001", 20]]);
  for (const d of [-21, -14, -7]) await venda(d, joana, cli.vila!, [["ACU001", 40], ["LEI001", 48], ["OLE900", 20]]);
  await venda(-9, joana, cli.irmaos!, [["DET500", 48], ["SAB016", 12], ["DES002", 12]]);
  await venda(-8, joana, cli.bela!, [["ARZ005", 80], ["FEJ001", 120], ["LEI001", 96]]);
  await venda(-4, joana, cli.posto!, [["GUA002", 120], ["AGU012", 40], ["PAP012", 30]]);
  await venda(-5, pedro, cli.terra!, [["ARZ005", 120], ["OLE900", 100], ["FEJ001", 150]]);
  await venda(-2, pedro, cli.terra!, [["SAB016", 90], ["LEI001", 200]]);
  await venda(-6, lia, cli.avenida!, [["ARZ005", 220], ["PAP012", 130]]);
  await venda(-1, lia, cli.avenida!, [["CAF500", 2], ["GUA002", 310], ["DET500", 400]]);
  const mes = DIA.slice(0, 7);
  for (const [id, valor] of [[joana, "18000,00"], [pedro, "16000,00"], [lia, "20000,00"]] as const) {
    const m = await pg.request.put(`/v1/crm-campo/metas/${id}`, { headers: h, data: { mes, valor, positivacao_pct: 80, mix_linhas: 4, clientes_novos: 2, bonus_meta: "300,00", bonus_mix: "100,00" } });
    expect(m.ok(), await m.text()).toBeTruthy();
  }
  await admin.post("/rotas-visita", { vendedor_id: joana, data: DIA, nome: "Brotas e Matatu", paradas: ["jorge", "vila", "irmaos", "bela", "posto"].map((k) => ({ cliente_id: cli[k] })) });
  await admin.post("/crm-campo/execucao/campanhas", { nome: "Café Alvorada na gôndola", itens: [
    { tipo: "presenca", texto: "Café Alvorada na gôndola" },
    { tipo: "presenca", texto: "Cartaz da promoção" },
    { tipo: "preco", texto: "Preço do café concorrente" },
    { tipo: "sim_nao", texto: "Concorrente em promoção?", obrigatorio: true },
  ] });

  const apiJ = await playwrightRequest.newContext({ baseURL: URL_APP });
  const j = await apiLogada(apiJ, emails("joana"), { verificarGet: true });
  const diaTodo = (d: string) => `${d}T00:00:00-03:00`;
  await j.post("/agenda/itens", { tipo: "retorno", dia_todo: true, inicio: diaTodo(somarDias(DIA, -2)), titulo: "Ligar sobre o pedido de fim de ano", pessoa_id: cli.bela });
  await j.post("/agenda/itens", { tipo: "tarefa", dia_todo: true, inicio: diaTodo(DIA), titulo: "Levar tabela nova de preços" });
  await j.post("/agenda/itens", { tipo: "tarefa", dia_todo: true, inicio: diaTodo(DIA), titulo: "Cobrar boleto vencido do São Jorge" });
  await j.post("/crm-campo/oportunidades", { titulo: "Café na ponta de gôndola", cliente_id: cli.irmaos, valor: "1800", proxima_acao: "Levar proposta", proxima_acao_em: somarDias(DIA, -1) });

  // a entrega do dia: um pedido do Posto Norte na carga da própria vendedora
  const paraEntregar = await venda(-1, joana, cli.posto!, [["AGU012", 10], ["GUA002", 24]], 0);
  await caixaParaEntregadores(pg.request, h, [joana]);
  await admin.post("/entregas", { entregador_id: joana, paradas: [{ pedido_id: paraEntregar, receber: true }] });

  // ---------- o dia ----------
  const aparelho = async (largura: number, altura: number, escala: number) => {
    const c = await browser.newContext({ baseURL: URL_APP, viewport: { width: largura, height: altura }, deviceScaleFactor: escala, hasTouch: true, isMobile: true, locale: "pt-BR", timezoneId: "America/Sao_Paulo", permissions: ["geolocation"], geolocation: gps(CLIENTES[0]!.onde) });
    await c.route("**/tile.openstreetmap.org/**", (r) => r.fulfill({ status: 200, contentType: "image/png", body: telha }));
    c.setDefaultTimeout(15_000);
    abertos.push(c);
    return c;
  };
  const ctx = await aparelho(390, 844, 3);
  const p = await ctx.newPage();

  const foto = async (nome: string, pagina: Page = p) => {
    await assentar(pagina);
    await info.attach(nome, { body: await pagina.screenshot({ caret: "hide" }), contentType: "image/png" });
  };
  const passo = async (nome: string, fazer: () => Promise<void>) => {
    try {
      await fazer();
    } catch (e) {
      erros.push(`${nome}: ${(e as Error).message.split("\n").slice(0, 6).join(" | ")}`);
      await info.attach(`ERRO-${nome}`, { body: await p.screenshot(), contentType: "image/png" }).catch(() => undefined);
      await ctx.setOffline(false);
    }
  };
  const semAviso = async () => {
    await expect(p.locator(".toast")).toHaveCount(0, { timeout: 9_000 }).catch(() => undefined);
  };
  const parada = (nome: string) => p.getByTestId("campo-parada").filter({ hasText: nome });
  const folha = () => p.getByRole("dialog");

  // abre o grupo do catálogo só se estiver fechado (clicar num grupo aberto o fecha)
  const abrirGrupo = async (pg: typeof p, nome: string) => {
    const cab = pg.getByTestId("campo-grupo").filter({ hasText: nome }).locator(".cp-gh");
    await expect(cab).toBeVisible();
    if ((await cab.getAttribute("aria-expanded")) !== "true") await cab.click();
    await expect(cab).toHaveAttribute("aria-expanded", "true");
  };

  await passo("abrir", async () => {
    await entrar(p, emails("joana"), { aguardarSaida: true });
    await p.goto("/campo");
    await expect(p.getByTestId("campo-catalogo")).toBeVisible();
    await expect.poll(async () => (await guardado(p, "catalogo")).length, { timeout: 40_000 }).toBeGreaterThanOrEqual(12);
    await expect.poll(async () => (await guardado(p, "clientes")).length, { timeout: 40_000 }).toBeGreaterThanOrEqual(5);
    await semAviso();
    await foto("01-abrir-app");
    await p.getByTestId("campo-mais").click();
    await expect(p.getByTestId("campo-hoje-link")).toBeVisible();
    await foto("02-menu-mais");
  });

  await passo("hoje", async () => {
    await p.goto("/campo/hoje");
    await expect(p.getByTestId("hoje-parada").first()).toBeVisible();
    await expect(p.getByTestId("hoje-tarefa").first()).toBeVisible();
    await foto("03-hoje-manha");
    await aplicarTema(p, "dark");
    await foto("03b-hoje-escuro");
    await aplicarTema(p, "light");
    await p.getByTestId("hoje-sec-retornos").scrollIntoViewIfNeeded();
    await p.mouse.wheel(0, 500);
    await foto("03c-hoje-retornos");
  });

  await passo("rota", async () => {
    await p.goto("/campo/rota");
    await expect(p.getByTestId("campo-parada").first()).toBeVisible();
    await foto("04-minha-rota");
    await parada("Mercadinho São Jorge").scrollIntoViewIfNeeded();
    await p.evaluate(() => window.scrollBy(0, 160));
    await foto("04b-minha-rota-paradas");
  });

  await passo("cliente", async () => {
    await p.goto("/campo/rota");
    await parada("Mercadinho São Jorge").getByTestId("campo-parada-360").click();
    await expect(p.getByTestId("crm-360")).toBeVisible();
    await foto("05-cliente-antes-da-visita");
    await p.getByTestId("crm-compras").scrollIntoViewIfNeeded();
    await foto("05b-cliente-historico");
  });

  await passo("checkin", async () => {
    await ctx.setGeolocation(gps(CLIENTES[0]!.onde));
    await p.goto("/campo/rota");
    await parada("Mercadinho São Jorge").getByTestId("campo-parada-checkin").click();
    await expect(p.getByTestId("campo-checkin-gps")).not.toHaveAttribute("data-estado", "lendo");
    await semAviso();
    await foto("06-check-in");
    await p.getByTestId("campo-checkin-pedido").click();
    await expect(p.getByTestId("campo-pedido")).toBeVisible();
    await semAviso();
    await foto("07-pedido-vazio");
  });

  await passo("sugestao", async () => {
    await p.getByTestId("campo-sugestao-link").click();
    await expect(p.getByTestId("sugestao-item").first()).toBeVisible();
    await foto("08-sugestao-de-pedido");
  });

  await passo("catalogo", async () => {
    await p.goto("/campo");
    await expect(p.getByTestId("campo-grupo").first()).toBeVisible();
    await abrirGrupo(p, "Mercearia");
    await expect(linhaCat(p, "Arroz")).toBeVisible();
    await foto("09-catalogo");
    for (const n of [item.ARZ005!.nome, item.FEJ001!.nome]) await linhaCat(p, n).getByRole("button", { name: `Adicionar ${n}` }).click();
    for (let i = 0; i < 4; i++) await linhaCat(p, item.ARZ005!.nome).getByRole("button", { name: `Mais ${item.ARZ005!.nome}` }).click();
    await semAviso();
    await p.getByRole("searchbox", { name: "Buscar produto" }).fill("acucar");
    await expect(p.getByTestId("campo-resumo")).toBeVisible();
    await expect(p.getByTestId("campo-produto")).toHaveCount(1);
    await foto("09b-catalogo-busca");
    await linhaCat(p, item.ACU001!.nome).getByRole("button", { name: `Abrir ${item.ACU001!.nome}` }).click();
    await expect(p.getByTestId("campo-folha")).toBeVisible();
    await folha().getByRole("button", { name: "Mais 5" }).click();
    await foto("10-folha-do-produto");
    await p.getByTestId("campo-folha-adicionar").click();
    await semAviso();
    await p.getByRole("searchbox", { name: "Buscar produto" }).fill("detergente");
    await adicionarAoPedido(p, item.DET500!.nome);
    await p.getByRole("searchbox", { name: "Buscar produto" }).fill("");
    await semAviso();
    await expect(p.getByTestId("campo-resumo")).toHaveCount(0);
    await abrirGrupo(p, "Mercearia");
    await expect(linhaCat(p, item.ARZ005!.nome)).toBeVisible();
    await p.getByTestId("campo-grupo").filter({ hasText: "Mercearia" }).evaluate((e) => {
      e.scrollIntoView({ block: "start" });
      window.scrollBy(0, -96);
    });
    await foto("09c-catalogo-com-pedido");
  });

  await passo("pedido", async () => {
    await p.goto("/campo/pedido");
    await expect(p.getByTestId("campo-linha")).toHaveCount(4);
    await foto("11-pedido");
    await aplicarTema(p, "dark");
    await foto("11b-pedido-escuro");
    await aplicarTema(p, "light");
  });

  await passo("pagamento", async () => {
    await p.goto("/campo/pedido");
    await p.getByTestId("campo-pagamento-card").click();
    await expect(folhaPag(p)).toBeVisible();
    await folhaPag(p).getByTestId("campo-pag-quando-dias15").click();
    await foto("12-pagamento");
    await folhaPag(p).getByTestId("campo-pag-confirmar").click();
    await expect(p.getByTestId("campo-passo-cta")).toContainText("Passo 4");
    await foto("12b-pedido-pronto");
  });

  await passo("revisar", async () => {
    await p.getByTestId("campo-passo-cta").click();
    await expect(p.getByTestId("campo-frase")).toBeVisible();
    await expect(p.getByText("Conferindo com o sistema…")).toHaveCount(0);
    await foto("13-revisao");
    await p.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
    await foto("13b-revisao-fim");
  });

  await passo("assinatura", async () => {
    await p.getByTestId("campo-assinar").click();
    await expect(p.getByTestId("assinatura-quadro").or(p.getByTestId("assinatura-permissao"))).toBeVisible();
    if (await p.getByTestId("assinatura-permitir").isVisible()) await p.getByTestId("assinatura-permitir").click();
    await desenharAssinatura(p, true);
    await foto("14-assinatura");
    await p.getByTestId("assinatura-confirmar").click();
    await expect(p).toHaveURL(/\/campo\/rascunhos$/);
    await foto("14b-assinado");
  });

  await passo("enviado", async () => {
    await p.goto("/campo/rascunhos");
    await p.getByTestId("campo-rascunho-enviar").first().click();
    await expect(p.getByTestId("campo-rascunho")).toHaveCount(0);
    await p.getByRole("tab", { name: /No sistema/ }).click();
    await expect(p.getByTestId("campo-no-sistema").first()).toBeVisible();
    await foto("15-pedido-enviado");
  });

  await passo("offline", async () => {
    await ctx.setGeolocation(gps(CLIENTES[1]!.onde));
    await p.goto("/campo/rota");
    await expect(parada("Padaria Pão da Vila")).toBeVisible();
    await semAviso();
    await ctx.setOffline(true);
    await p.reload();
    await expect(parada("Padaria Pão da Vila")).toBeVisible();
    await foto("16-rota-sem-sinal");
    await parada("Padaria Pão da Vila").getByTestId("campo-parada-checkin").click();
    await expect(p.getByTestId("campo-checkin-gps")).not.toHaveAttribute("data-estado", "lendo");
    await p.getByTestId("campo-checkin-pedido").click();
    await expect(p.getByTestId("campo-pedido")).toBeVisible();
    for (const n of [item.ACU001!.nome, item.OLE900!.nome, item.LEI001!.nome]) await adicionarAoPedido(p, n);
    await p.goto("/campo/pedido");
    if (!(await p.getByTestId("campo-cliente-card").innerText()).includes("Padaria")) await clienteDoCache(p, "Padaria Pão da Vila");
    await p.getByTestId("campo-pagamento-card").click();
    await folhaPag(p).getByTestId("campo-pag-confirmar").click();
    await p.getByTestId("campo-passo-cta").click();
    await expect(p.getByTestId("campo-enviar-offline")).toBeVisible();
    await semAviso();
    await foto("17-revisao-sem-sinal");
    await p.getByTestId("campo-enviar").click();
    await expect(p).toHaveURL(/\/campo\/rascunhos$/);
    await semAviso();
    await foto("18-guardado-no-aparelho");
  });

  await passo("sincronia", async () => {
    await p.locator('.cp-fbar a[href="/campo/rascunhos"]').click();
    await ctx.setOffline(false);
    await expect(p.getByTestId("campo-sincronia")).toBeVisible({ timeout: 40_000 });
    await expect(p.getByTestId("campo-sincronia-enviado").first()).toBeVisible({ timeout: 40_000 });
    await semAviso();
    await foto("19-sinal-voltou");
    await p.getByTestId("campo-sincronia-fechar").click();
  });

  await passo("visita", async () => {
    await ctx.setGeolocation(gps(CLIENTES[2]!.onde));
    await p.goto("/campo/rota");
    await parada("Mercearia Dois Irmãos").getByTestId("campo-parada-checkin").click();
    await expect(p.getByTestId("campo-checkin-gps")).not.toHaveAttribute("data-estado", "lendo");
    await p.getByTestId("campo-checkin-iniciar").click();
    await expect(parada("Mercearia Dois Irmãos").getByTestId("campo-parada-checkout")).toBeVisible();
    await semAviso();
    await parada("Mercearia Dois Irmãos").scrollIntoViewIfNeeded();
    await p.evaluate(() => window.scrollBy(0, 160));
    await foto("20-visita-em-andamento");
  });

  await passo("execucao", async () => {
    await p.goto("/campo/rota");
    await parada("Mercearia Dois Irmãos").getByTestId("campo-parada-execucao").click();
    await expect(p.getByTestId("ex-checklist")).toBeVisible();
    await p.getByTestId("ex-foto-input").setInputFiles({ name: "gondola.png", mimeType: "image/png", buffer: gondola });
    await expect(p.getByTestId("ex-foto")).toHaveCount(1);
    await p.getByTestId("ex-item").filter({ hasText: "Café Alvorada" }).getByRole("button", { name: "Presente" }).click();
    await p.getByTestId("ex-item").filter({ hasText: "Cartaz" }).getByRole("button", { name: "Ausente" }).click();
    await p.getByLabel("Preço do café concorrente").fill("17,90");
    await p.getByTestId("ex-item").filter({ hasText: "Concorrente em promoção" }).getByRole("button", { name: "Não" }).click();
    await semAviso();
    await p.evaluate(() => window.scrollTo(0, 0));
    await foto("21-foto-da-gondola");
    await p.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
    await foto("21b-checklist-da-gondola");
    await p.getByTestId("ex-concluir").click();
    await expect(p.getByTestId("campo-rota")).toBeVisible();
  });

  await passo("checkout", async () => {
    await p.goto("/campo/rota");
    await parada("Mercearia Dois Irmãos").getByTestId("campo-parada-checkout").click();
    await expect(p.getByTestId("crm-checkout")).toBeVisible();
    await p.getByTestId("crm-nao-vendeu").click();
    await folha().getByRole("button", { name: /estoque/i }).first().click().catch(async () => {
      await folha().locator(".rt-motivos button").first().click();
    });
    await semAviso();
    await foto("22-resultado-da-visita");
    await p.getByTestId("crm-checkout-concluir").click();
    await semAviso();
    await foto("22b-rota-depois-da-visita");
  });

  await passo("entrega", async () => {
    await p.goto("/campo/entregas");
    await expect(p.getByTestId("entrega-carga")).toBeVisible();
    await foto("23-entregas");
    await p.getByTestId("entrega-carga").click();
    await expect(p.getByTestId("campo-carga")).toBeVisible();
    await foto("23b-carga");
    await p.getByTestId("separar-papel").click();
    await p.getByRole("button", { name: "Marcar tudo e ir para a rota" }).click();
    await p.getByTestId("rota-sair").click();
    await p.getByTestId("parada-cheguei").click();
    await expect(p.getByTestId("parada-entregue")).toBeVisible();
    await semAviso();
    await foto("23c-parada-da-entrega");
  });

  await passo("metas", async () => {
    await p.goto("/campo/metas");
    await expect(p.getByTestId("metas-linha").first()).toBeVisible();
    await foto("24-metas");
    await p.getByTestId("metas-ranking").scrollIntoViewIfNeeded();
    await foto("24b-ranking");
  });

  await passo("fim", async () => {
    await p.goto("/campo/hoje");
    await expect(p.getByTestId("hoje-tarefa").first()).toBeVisible();
    await p.getByTestId("hoje-tarefa").filter({ hasText: "tabela nova" }).getByTestId("hoje-concluir").click();
    await semAviso();
    await p.reload();
    await expect(p.getByTestId("hoje-parada").first()).toBeVisible();
    await foto("25-hoje-fim-do-dia");
  });

  await passo("tablet", async () => {
    const tab = await aparelho(1180, 820, 2);
    const t = await tab.newPage();
    await entrar(t, emails("joana"), { aguardarSaida: true });
    await t.goto("/campo");
    await expect(t.getByTestId("campo-painel-pedido")).toBeVisible();
    await expect(t.getByTestId("campo-grupo").first()).toBeVisible();
    await abrirGrupo(t, "Mercearia");
    for (const n of [item.ARZ005!.nome, item.FEJ001!.nome, item.ACU001!.nome]) await linhaCat(t, n).getByRole("button", { name: `Adicionar ${n}` }).click();
    const painel = t.getByTestId("campo-painel-pedido");
    await painel.getByTestId("campo-cliente-card").click();
    await t.getByRole("option", { name: /Minimercado Bela Vista/ }).click();
    await t.getByTestId("campo-cliente-usar").click();
    await expect(t.locator(".toast")).toHaveCount(0, { timeout: 9_000 }).catch(() => undefined);
    await foto("26-tablet-catalogo-e-pedido", t);
  });

  await apiJ.dispose();
  for (const c of abertos) await c.close();
  // falha de propósito: é o que faz o relatório (com as capturas) subir como artefato
  throw new Error(`CAPTURAS PUBLICADAS (falha de propósito). Passos com erro: ${erros.length}\n${erros.join("\n")}`);
});
