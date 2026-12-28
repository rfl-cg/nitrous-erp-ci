import { mkdirSync, writeFileSync } from "node:fs";
import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { aplicarTema, medirLayout, rolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// Gerado por ~/nitrous-cache/bin/telas.sh: não vai para nenhum ramo. Modo «caixas» mede cada elemento; modo «fotos» grava as imagens.
const MODO = "fotos" as "caixas" | "fotos";
const TELAS = [{"nome": "entregas", "rota": "/campo/entregas", "abrir": []}, {"nome": "carga", "rota": "/campo/entregas/{carga}", "abrir": []}, {"nome": "parada", "rota": "/campo/entregas/{carga}", "abrir": ["parada"]}, {"nome": "separar", "rota": "/campo/entregas/{carga}", "abrir": ["carga-aba-separar"]}, {"nome": "rota", "rota": "/campo/rota", "abrir": []}, {"nome": "semana", "rota": "/campo/rota", "abrir": ["campo-rota-aba-semana"]}, {"nome": "visita", "rota": "/campo/execucao/{visitado}", "abrir": []}, {"nome": "vender", "rota": "/campo/execucao/{visitado}", "abrir": ["Vender"]}, {"nome": "checkout", "rota": "/campo/execucao/{visitado}", "abrir": ["Encerrar visita"]}] as { nome: string; rota: string; abrir: string[] }[];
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
  const preparo = async () => {     const { hoje, somarDias } = await import("./datas");
    const { SENHA: senhaPadrao, entrar } = await import("./helpers/empresa");
    const { caixaParaEntregadores } = await import("./helpers/entregas");
    const { escolherClienteDoCampo } = await import("./helpers/pedido-passos");
    const tenta = async (f: () => Promise<unknown>) => { try { await f(); } catch (e) { console.log("preparo opcional falhou: " + String(e).slice(0, 200)); } };
    const dia = hoje(); // data-real: fotos da rota e da carga do dia do servidor
    const formas = (await get("/formas-pagamento")) as { id: string }[];
    const grupo = await post("/grupos-acesso", { nome: "Campo Fotos", permissoes: ["rotas.visitar", "vendas.entregas.ver", "vendas.entregas.editar", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver", "precos.concorrentes.ver"] });
    const campoEmail = emailUnico("zzcampo", info);
    const func = (await post("/funcionarios", { nome: "Abigail Aparecida do Nascimento e Albuquerque Figueiredo", email: campoEmail, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: senhaPadrao } })).id as string;
    const nomes = [
      "Ana Souza Mercearia",
      "Comercial de Alimentos e Bebidas Nossa Senhora da Conceição Aparecida do Vale do Paraíba Ltda",
      "Bia",
      "Supermercado Horizonte Azul da Praia do Canto",
      "Padaria Pão Quente",
    ];
    const clientes: string[] = [];
    for (const [i, nome] of nomes.entries()) {
      const c = (await post("/clientes", { tipo_pessoa: "PF", nome: `${nome} ${i + 1}`, vendedor_id: func, celular: "27999991234", enderecos: [{ principal: true, logradouro: "Avenida Nossa Senhora dos Navegantes", numero: String(1200 + i), bairro: "Enseada do Suá", cidade: "Vitória", uf: "ES" }] })).id as string;
      clientes.push(c);
      await api.put(`/rotas-visita/ancoras/${c}`, { lat: -20.3155 + i * 0.004, lng: -40.2925 });
      await tenta(() => api.put(`/crm-campo/clientes/${c}/frequencia`, { frequencia: "semanal" }));
    }
    const segunda = somarDias(dia, -((new Date(`${dia}T12:00:00`).getDay() + 6) % 7));
    const rotaHoje = await post("/rotas-visita", { vendedor_id: func, data: dia, nome: "Praia do Canto, Enseada do Suá e Centro", paradas: clientes.slice(0, 4).map((cliente_id) => ({ cliente_id })) });
    for (let i = 0; i < 5; i++) {
      const d = somarDias(segunda, i);
      if (d !== dia) await tenta(() => post("/rotas-visita", { vendedor_id: func, data: d, nome: "Rota da semana", paradas: clientes.slice(0, 2).map((cliente_id) => ({ cliente_id })) }));
    }
    const vende = async (cliente: string, qtd: string, valor: string, prazo?: string) => (await post("/vendas", { cliente_id: cliente, data: dia, ...(prazo ? { prazo_entrega: prazo } : {}), itens: [{ item_id: ids.produto, quantidade: qtd }], parcelas: [{ vencimento: dia, valor, forma_id: formas[0]!.id }] })).id as string;
    const v1 = await vende(clientes[0]!, "2", "55,80");
    const v2 = await vende(clientes[1]!, "4", "111,60");
    const v3 = await vende(clientes[2]!, "1", "27,90");
    await vende(clientes[3]!, "3", "83,70", somarDias(dia, -3)); // entrega atrasada, ainda fora de carga
    await vende(clientes[4]!, "1", "27,90", dia);
    await caixaParaEntregadores(page.request, api.cabecalho, [func]);
    const carga = await post("/entregas", { entregador_id: func, paradas: [{ pedido_id: v1, receber: true }, { pedido_id: v2, receber: true }, { pedido_id: v3, receber: true }] });
    ids.carga = carga.id;
    ids.visitado = clientes[0]!;
    await tenta(() => post("/crm-campo/execucao/campanhas", { nome: "Campanha de gôndola", itens: [{ tipo: "presenca", texto: "Material de ponto de venda instalado e visível na ponta de gôndola" }, { tipo: "preco", texto: "Preço do concorrente" }] }));
    await tenta(() => post("/crm-campo/oportunidades", { titulo: "Fornecimento quinzenal de mercearia e bebidas para as três filiais", vendedor_id: func, cliente_id: clientes[1], valor: "4150000", proxima_acao: "Ligar sobre o desconto", proxima_acao_em: somarDias(dia, -2) }));
    await tenta(() => post("/crm-campo/cadencias", { nome: "Primeiros quinze dias de cliente novo", descricao: "Contato, mensagem e visita", passos: [{ dias_depois: 0, tipo: "ligar", titulo: "Apresentar a empresa" }, { dias_depois: 7, tipo: "visita", titulo: "Levar o catálogo" }] }));

    // Modo vendedor: visita em andamento num cliente, pedido aberto de outro e a carga já com uma parada entregue
    const comoCampo = async () => {
      await page.context().clearCookies();
      await entrar(page, campoEmail, { aguardarSaida: true });
      const vendedor = await apiLogada(page.request, campoEmail);
      await vendedor.post(`/entregas/${carga.id}/sair`, {});
      const paradas = (await vendedor.get(`/entregas/${carga.id}`)).paradas as { id: string }[];
      await vendedor.post(`/entregas/${carga.id}/paradas/${paradas[2]!.id}/chegou`, { lat: -20.3075, lng: -40.2925 });
      await tenta(() => vendedor.post(`/entregas/${carga.id}/paradas/${paradas[2]!.id}/entregar`, { recebeu_nome: "Ana", forma_recebimento: "dinheiro", valor_recebido: "10,00", foto: "data:image/jpeg;base64," + Buffer.from("\xff\xd8\xff\xe0" + "j".repeat(200), "latin1").toString("base64") }));
      await vendedor.post("/campo/visitas", { id: crypto.randomUUID(), cliente_id: clientes[0], rota_id: rotaHoje.id, checkin_em: new Date(Date.now() - 18 * 60_000).toISOString(), resultado: "em_andamento", lat: -20.3155, lng: -40.2925 }); // data-real: fotos da rota e da carga do dia do servidor
      await page.goto("/campo/pedido");
      await escolherClienteDoCampo(page, `${nomes[3]} 4`);
      await page.getByTestId("campo-comeco-catalogo").click();
      await page.getByLabel("Buscar produto").fill("Arroz");
      await page.getByRole("button", { name: "Adicionar Arroz tipo 1 5 kg" }).click();
      await page.goto("/campo/rota");
    };
    await comoCampo();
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

