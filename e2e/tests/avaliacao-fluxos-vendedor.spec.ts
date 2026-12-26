import { expect, request as playwrightRequest, test, type BrowserContext, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailsUnicos, entrar, SENHA } from "./helpers/empresa";
import { folhaPag, guardado, linhaCat } from "./helpers/pedido-passos";
import { caixaParaEntregadores } from "./helpers/entregas";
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

test("fluxos do vendedor medidos", async ({ browser, baseURL }, info) => {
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
    { k: "quitanda", nome: "Quitanda da Praça", resp: "Seu Bento", rua: "Rua da Praça", num: "15", bairro: "Brotas", onde: ponto(650, -200), vend: joana },
    { k: "avenida", nome: "Empório da Avenida", resp: "Márcio", rua: "Av. Central", num: "210", bairro: "Centro", onde: ponto(-800, -100), vend: lia },
  ];
  const cli: Record<string, string> = {};
  for (const [i, c] of CLIENTES.entries()) {
    cli[c.k] = (await admin.post("/clientes", { tipo_pessoa: "PJ", nome: c.nome, razao_social: `${c.nome} Ltda`, documento: cnpj(`9900000${i + 1}0001`), responsavel: c.resp, celular: `(71) 90000-00${10 + i}`, vendedor_id: c.vend, limite_credito: "80000.00", enderecos: [{ principal: true, logradouro: c.rua, numero: c.num, bairro: c.bairro, cidade: "Salvador", uf: "BA" }] })).id;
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
  await venda(-40, joana, cli.quitanda!, [["ARZ005", 5], ["ACU001", 10]], -10);
  await venda(-12, joana, cli.quitanda!, [["ARZ005", 6], ["FEJ001", 10], ["OLE900", 8]]);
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

  // ---------- medição ----------
  type Medida = { fluxo: string; ok: boolean; toques: number; campos: number; teclas: number; telas: string[]; folhas: string[]; rolagem_telas: number; erro?: string };
  const medidas: Medida[] = [];
  const ctx = await browser.newContext({ baseURL: URL_APP, viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, hasTouch: true, isMobile: true, locale: "pt-BR", timezoneId: "America/Sao_Paulo", permissions: ["geolocation"], geolocation: gps(CLIENTES[0]!.onde) });
  abertos.push(ctx);
  ctx.setDefaultTimeout(12_000);
  await ctx.route("**/tile.openstreetmap.org/**", (r) => r.fulfill({ status: 200, contentType: "image/png", body: telha }));
  // conta só o que a pessoa faz: toque de verdade, campo em que digitou, tecla, rolagem, tela e folha por que passou
  await ctx.addInitScript(() => {
    const m = { toques: 0, campos: new Set<Element>(), teclas: 0, rol: 0, y: 0, telas: [] as string[], folhas: [] as string[] };
    (window as unknown as { __m: typeof m }).__m = m;
    document.addEventListener("click", (e) => { if (e.isTrusted) m.toques++; }, true);
    document.addEventListener("input", (e) => { const t = e.target as HTMLInputElement; m.campos.add(t); m.teclas += Math.max(1, (e as InputEvent).data?.length ?? t.value?.length ?? 1); }, true);
    document.addEventListener("scroll", () => { m.rol += Math.abs(window.scrollY - m.y); m.y = window.scrollY; }, true);
    const olhar = () => {
      if (m.telas[m.telas.length - 1] !== location.pathname) m.telas.push(location.pathname);
      const d = [...document.querySelectorAll('[role="dialog"]')].map((x) => x.getAttribute("aria-label") || (x.getAttribute("aria-labelledby") && document.getElementById(x.getAttribute("aria-labelledby")!)?.textContent) || "folha").join(" + ");
      if (d && m.folhas[m.folhas.length - 1] !== d) m.folhas.push(d);
      if (!d && m.folhas[m.folhas.length - 1] !== "") m.folhas.push("");
    };
    setInterval(olhar, 60);
  });
  const p = await ctx.newPage();
  const foto = async (nome: string) => {
    await assentar(p);
    await info.attach(nome, { body: await p.screenshot({ caret: "hide" }), contentType: "image/png" });
  };
  const semAviso = () => expect(p.locator(".toast")).toHaveCount(0, { timeout: 9_000 }).catch(() => undefined);
  /** Cada fluxo começa com o app recém-aberto na tela em que ele abre hoje («/campo») e só anda tocando. */
  const fluxo = async (nome: string, fazer: () => Promise<void>, preparar?: () => Promise<void>) => {
    await ctx.setOffline(false);
    await p.goto("/campo");
    await expect(p.getByTestId("campo-catalogo")).toBeVisible();
    await preparar?.();
    await p.goto("/campo");
    await expect(p.getByTestId("campo-catalogo")).toBeVisible();
    await assentar(p);
    let erro: string | undefined;
    try {
      await fazer();
      await p.waitForTimeout(150);
    } catch (e) {
      erro = (e as Error).message.split("\n").slice(0, 5).join(" | ");
      await info.attach(`ERRO-${nome}`, { body: await p.screenshot(), contentType: "image/png" }).catch(() => undefined);
    }
    const r = await p.evaluate(() => {
      const m = (window as unknown as { __m: { toques: number; campos: Set<Element>; teclas: number; rol: number; telas: string[]; folhas: string[] } }).__m;
      return { toques: m.toques, campos: m.campos.size, teclas: m.teclas, telas: m.telas, folhas: m.folhas.filter(Boolean), rolagem_telas: Math.round((m.rol / window.innerHeight) * 10) / 10 };
    });
    medidas.push({ fluxo: nome, ok: !erro, ...r, erro });
    if (!erro) await foto(`fim-${nome}`);
  };
  const parada = (nome: string) => p.getByTestId("campo-parada").filter({ hasText: nome });
  const barraPedido = () => p.getByTestId("campo-barra-pedido");
  const cincoProdutos = async () => {
    for (const [k, q] of [["ARZ005", "12"], ["FEJ001", "20"], ["ACU001", "20"], ["DET500", "24"], ["OLE900", "6"]] as const) {
      const n = item[k]!.nome;
      const b = p.getByRole("searchbox", { name: "Buscar produto" });
      await b.click();
      await b.fill(n.split(" ")[0]!.toLowerCase());
      await linhaCat(p, n).getByRole("button", { name: `Adicionar ${n}` }).click();
      await linhaCat(p, n).getByTestId("campo-qtd").click();
      await linhaCat(p, n).getByTestId("campo-qtd-campo").fill(q);
      await linhaCat(p, n).getByTestId("campo-qtd-campo").press("Enter");
    }
  };
  const pagarEEnviar = async () => {
    await p.getByTestId("campo-passo-cta").click();
    await folhaPag(p).getByTestId("campo-pag-confirmar").click();
    await expect(p.getByTestId("campo-passo-cta")).toContainText("Passo 4");
    await p.getByTestId("campo-passo-cta").click();
    await expect(p.getByText("Conferindo com o sistema…")).toHaveCount(0);
    await foto(`revisar-${medidas.length}`);
    await p.getByTestId("campo-enviar").click();
    await expect(p.getByTestId("campo-card-envio")).toBeVisible();
  };
  const checkin = async (nome: string, k: number) => {
    await ctx.setGeolocation(gps(CLIENTES[k]!.onde));
    await parada(nome).getByTestId("campo-parada-checkin").click();
    await expect(p.getByTestId("campo-checkin-gps")).not.toHaveAttribute("data-estado", "lendo");
  };

  await entrar(p, emails("joana"), { aguardarSaida: true });
  await p.goto("/campo");
  await expect.poll(async () => (await guardado(p, "catalogo")).length, { timeout: 40_000 }).toBeGreaterThanOrEqual(12);
  await expect.poll(async () => (await guardado(p, "clientes")).length, { timeout: 40_000 }).toBeGreaterThanOrEqual(5);
  await semAviso();

  // ---------- retrato de cada tela, antes de mexer ----------
  type Retrato = Record<string, unknown>;
  const retratos: Retrato[] = [];
  const retrato = async (nome: string) => {
    await semAviso();
    await assentar(p);
    await p.evaluate(() => window.scrollTo(0, 0));
    retratos.push({ tela: nome, ...(await p.evaluate(() => {
      const W = innerWidth, H = innerHeight;
      const vis = (e: Element) => { const r = e.getBoundingClientRect(); const s = getComputedStyle(e); return r.width > 1 && r.height > 1 && s.visibility !== "hidden" && s.display !== "none" && s.opacity !== "0"; };
      const dlg = [...document.querySelectorAll('[role="dialog"]')].filter(vis).pop();
      const raiz: ParentNode = dlg ?? document;
      const ctl = [...raiz.querySelectorAll('a[href],button,input,select,textarea,summary,[role="tab"],[role="option"],[role="radio"]')].filter(vis);
      const nome = (e: Element) => (e.getAttribute("aria-label") || (e as HTMLElement).innerText || (e as HTMLInputElement).placeholder || "").replace(/\s+/g, " ").trim().slice(0, 60);
      const na1 = ctl.filter((e) => { const r = e.getBoundingClientRect(); return r.top < H && r.bottom > 0 && r.left < W && r.right > 0; });
      const destinos: Record<string, string[]> = {};
      for (const a of ctl.filter((e) => e.tagName === "A")) (destinos[a.getAttribute("href")!] ??= []).push(nome(a));
      const textos: Record<string, number> = {};
      for (const e of [...raiz.querySelectorAll("*")].filter((e) => e.children.length === 0 && vis(e))) { const t = (e.textContent ?? "").trim(); if (t.length > 2) textos[t] = (textos[t] ?? 0) + 1; }
      const tam: Record<string, number> = {};
      for (const e of [...raiz.querySelectorAll("*")].filter((e) => vis(e) && [...e.childNodes].some((n) => n.nodeType === 3 && n.textContent!.trim()))) { const f = getComputedStyle(e).fontSize; tam[f] = (tam[f] ?? 0) + 1; }
      const fixos = [...document.querySelectorAll("*")].filter((e) => ["fixed", "sticky"].includes(getComputedStyle(e).position) && vis(e)).map((e) => ({ c: String((e as HTMLElement).className).slice(0, 40), h: Math.round(e.getBoundingClientRect().height), y: Math.round(e.getBoundingClientRect().top) }));
      const alvo = (e: Element) => { const r = (e.closest("label") ?? e).getBoundingClientRect(); return r.height < 43.5 || r.width < 43.5; };
      return {
        folha: dlg ? (dlg.getAttribute("aria-label") ?? "sim") : null,
        controles_total: ctl.length, controles_1a_tela: na1.length, rotulos_1a_tela: na1.map(nome),
        altura_em_telas: Math.round((document.documentElement.scrollHeight / H) * 10) / 10,
        destinos_repetidos: Object.fromEntries(Object.entries(destinos).filter(([, v]) => v.length > 1)),
        textos_repetidos: Object.fromEntries(Object.entries(textos).filter(([, v]) => v > 1).slice(0, 14)),
        tamanhos_de_texto: tam, menores_que_12: Object.entries(tam).filter(([k]) => parseFloat(k) < 12).reduce((t, [, v]) => t + v, 0),
        alvos_menores_que_44: ctl.filter(alvo).map(nome).slice(0, 14), fixos,
      };
    })) });
    await info.attach(`tela-${nome}`, { body: await p.screenshot({ caret: "hide", fullPage: false }), contentType: "image/png" });
    await info.attach(`inteira-${nome}`, { body: await p.screenshot({ caret: "hide", fullPage: true }), contentType: "image/png" });
  };
  const ver = async (nome: string, url: string, sinal: () => Promise<void>) => {
    try { await p.goto(url); await sinal(); await retrato(nome); } catch (e) { erros.push(`${nome}: ${(e as Error).message.split("\n").slice(0, 4).join(" | ")}`); await info.attach(`ERRO-tela-${nome}`, { body: await p.screenshot(), contentType: "image/png" }).catch(() => undefined); }
  };
  const vejo = (id: string) => () => expect(p.getByTestId(id).first()).toBeVisible();
  await ver("01-catalogo", "/campo", vejo("campo-grupo"));
  await ver("02-mais", "/campo", async () => { await p.getByTestId("campo-mais").click(); await expect(p.getByTestId("campo-hoje-link")).toBeVisible(); });
  await ver("03-hoje", "/campo/hoje", vejo("hoje-parada"));
  await ver("04-rota", "/campo/rota", vejo("campo-parada"));
  await ver("05-pedido-vazio", "/campo/pedido", vejo("campo-pedido"));
  await ver("06-escolher-cliente", "/campo/pedido", async () => { await p.getByTestId("campo-cliente-card").click(); await expect(p.getByRole("option").first()).toBeVisible(); });
  await ver("07-ficha-do-cliente", "/campo/rota", async () => { await parada("Mercadinho São Jorge").getByTestId("campo-parada-360").click(); await expect(p.getByTestId("crm-compras")).toBeVisible(); });
  await ver("08-pedidos", "/campo/rascunhos", vejo("campo-rascunhos"));
  await ver("09-metas", "/campo/metas", vejo("metas-linha"));
  await ver("10-oportunidades", "/campo/oportunidades", async () => { await p.waitForTimeout(1500); });
  await ver("11-entregas", "/campo/entregas", vejo("entrega-carga"));

  // ---------- os fluxos ----------
  await fluxo("01 abrir o 1o check-in pelo cartao da rota", async () => {
    await p.getByTestId("campo-cartao-rota").click();
    await checkin("Mercadinho São Jorge", 0);
  });
  await fluxo("02 abrir o 1o check-in por Hoje", async () => {
    await p.getByTestId("campo-mais").click();
    await p.getByTestId("campo-hoje-link").click();
    await p.getByTestId("hoje-parada-abrir").first().click();
    await expect(p.getByTestId("campo-checkin")).toBeVisible();
  });
  await fluxo("03 quem me deve e o que comprou (cliente fora da rota)", async () => {
    await barraPedido().click();
    await p.getByTestId("campo-cliente-card").click();
    const b = p.getByPlaceholder("Nome, CNPJ ou telefone");
    await b.click();
    await b.fill("quitanda");
    await p.getByRole("option", { name: /Quitanda da Praça/ }).click();
    await expect(p.getByTestId("campo-cliente-ficha")).toBeVisible();
    await foto("ficha-na-escolha-do-cliente");
  });
  await fluxo("04 preco e estoque de um produto", async () => {
    const b = p.getByRole("searchbox", { name: "Buscar produto" });
    await b.click();
    await b.fill("det");
    await expect(linhaCat(p, item.DET500!.nome)).toBeVisible();
  });
  await fluxo("05 quanto falta para a meta", async () => {
    await p.getByTestId("campo-mais").click();
    await p.getByTestId("campo-metas-link").click();
    await expect(p.getByTestId("metas-linha").first()).toBeVisible();
  });
  await fluxo("06 pedido por telefone, 5 produtos, cliente fora da rota", async () => {
    await barraPedido().click();
    await p.getByTestId("campo-cliente-card").click();
    const b = p.getByPlaceholder("Nome, CNPJ ou telefone");
    await b.click();
    await b.fill("quitanda");
    await p.getByRole("option", { name: /Quitanda da Praça/ }).click();
    await p.getByTestId("campo-cliente-usar").click();
    await foto("pedido-comeco");
    await p.getByTestId("campo-comeco-catalogo").click();
    await cincoProdutos();
    await foto("catalogo-com-5");
    await barraPedido().click();
    await foto("pedido-com-5");
    await pagarEEnviar();
  });
  await fluxo("07 visita com pedido de 5 produtos", async () => {
    await p.getByTestId("campo-cartao-rota").click();
    await checkin("Mercadinho São Jorge", 0);
    await foto("checkin");
    await p.getByTestId("campo-checkin-pedido").click();
    await p.getByTestId("campo-comeco-catalogo").click();
    await cincoProdutos();
    await barraPedido().click();
    await pagarEEnviar();
  });
  await fluxo("08 visita repetindo o ultimo pedido", async () => {
    await p.getByTestId("campo-cartao-rota").click();
    await checkin("Padaria Pão da Vila", 1);
    await p.getByTestId("campo-checkin-pedido").click();
    await p.getByTestId("campo-repetir-ultimo").click();
    await expect(p.getByTestId("campo-linha").first()).toBeVisible();
    await foto("pedido-repetido");
    await pagarEEnviar();
  });
  await fluxo("09 visita sem venda", async () => {
    await p.getByTestId("campo-cartao-rota").click();
    await checkin("Mercearia Dois Irmãos", 2);
    await p.getByTestId("campo-checkin-sem-pedido").click();
    await p.getByRole("button", { name: "Estoque cheio" }).click();
    await p.getByTestId("campo-checkin-registrar").click();
    await expect(p.getByTestId("campo-checkin")).toHaveCount(0);
  });
  await fluxo("10 situacao do pedido que enviei", async () => {
    await p.locator('.cp-fbar a[href="/campo/rascunhos"]').click();
    await p.getByRole("tab", { name: /No sistema/ }).click();
    await expect(p.getByTestId("campo-no-sistema").first()).toBeVisible();
  });
  await fluxo("11 cliente novo ate voltar ao pedido", async () => {
    await barraPedido().click();
    await p.getByTestId("campo-cliente-card").click();
    await p.getByTestId("campo-cliente-novo").click();
    await foto("cliente-novo-1");
    for (let i = 0; i < 9 && !(await p.getByTestId("revisao").isVisible()); i++) {
      if (await p.getByTestId("nome").isVisible()) { await p.getByTestId("nome").click(); await p.getByTestId("nome").fill("Bar do Zeca"); }
      await p.getByTestId("assistente-proximo").click();
      await p.waitForTimeout(350);
    }
    await p.getByTestId("salvar").click();
    await expect(p.getByTestId("campo-cliente-card")).toContainText("Bar do Zeca");
  });
  await fluxo("12 minha entrega do dia", async () => {
    await p.getByTestId("campo-mais").click();
    await p.getByTestId("campo-mais-entregas").click();
    await expect(p.getByTestId("entrega-carga")).toBeVisible();
  });
  await fluxo("13 falar com o cliente (ligar) fora da rota", async () => {
    await barraPedido().click();
    await p.getByTestId("campo-cliente-card").click();
    await p.getByPlaceholder("Nome, CNPJ ou telefone").fill("quitanda");
    await p.getByRole("option", { name: /Quitanda da Praça/ }).click();
    await expect(p.locator('a[href^="tel:"]').first()).toBeVisible({ timeout: 4_000 });
  });

  await ver("12-hoje-depois", "/campo/hoje", vejo("hoje-parada"));
  await ver("13-pedidos-depois", "/campo/rascunhos", vejo("campo-rascunhos"));
  await info.attach("medidas.json", { body: JSON.stringify({ medidas, retratos, erros }, null, 1), contentType: "application/json" });
  for (const m of medidas) console.log(`MEDIDA ${JSON.stringify(m)}`);
  for (const e of erros) console.log(`ERRO-TELA ${e}`);
  await apiJ.dispose();
  for (const c of abertos) await c.close();
  throw new Error("MEDIDAS PUBLICADAS (falha de propósito, para o relatório subir como artefato)");
});
