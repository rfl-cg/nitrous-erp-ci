import { expect, type Page, test } from "@playwright/test";
import { cadastrar, codigoDoDono, conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { respostaProblema } from "./helpers/falhar-rota";
import { semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// Letra a 200% no celular e em 1366 px: nada passa da largura da janela nem da gaveta aberta. Nas larguras de tablet não se aplica.
async function conferirLetra200(page: Page, onde: string) {
  const antes = page.viewportSize()!;
  const celular = antes.width < 640;
  if (!celular && antes.width < 1200) return;
  const largura = celular ? antes.width : 1366;
  if (!celular) await page.setViewportSize({ width: largura, height: 768 });
  await page.evaluate(() => {
    const textos = [...document.querySelectorAll<HTMLElement>("body *")].map((el) => [el, parseFloat(getComputedStyle(el).fontSize), el.getAttribute("style")] as const);
    for (const [el, px, estilo] of textos) {
      el.dataset.estilo = estilo ?? "";
      el.style.fontSize = `${px * 2}px`;
    }
  });
  // a gaveta ainda pode estar entrando: mede até assentar
  const medir = () => page.evaluate((w) => {
    const achados: string[] = [];
    if (window.innerWidth > w) achados.push(`janela alargada para ${window.innerWidth} px`);
    for (const el of document.querySelectorAll<HTMLElement>(".drawer.on, .drawer.on .dr-b, .modal.on, .main .toolbar")) {
      if (el.scrollWidth > el.clientWidth + 1 || el.getBoundingClientRect().right > w + 1) achados.push(`${el.className}: ${el.scrollWidth} em ${el.clientWidth} px`);
    }
    return achados;
  }, largura);
  await expect.poll(medir, { message: `${onde}: com letra a 200% nada passa da largura` }).toEqual([]);
  await semRolagemLateral(page, { repetir: true, mensagem: `${onde}: rolagem lateral com letra a 200%` });
  await page.evaluate(() => {
    for (const el of document.querySelectorAll<HTMLElement>("[data-estilo]")) {
      el.setAttribute("style", el.dataset.estilo!);
      delete el.dataset.estilo;
    }
  });
  if (!celular) await page.setViewportSize(antes);
}

// SAAS-05: cupons do Nitrous no console do dono. O banco é comum aos perfis: cada um usa códigos e empresa próprios.
const run = Date.now().toString(36).toUpperCase();

test("cupons: criar, copiar, pausar, liberar uma empresa, retirar o benefício e excluir", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  const sufixo = `${info.project.name.toUpperCase()}-${run}`.slice(-20).replace(/^-/, "");
  const empresa = `Cupom ${info.project.name} ${run}`;
  await cadastrar(request, empresa, `cupom.${info.project.name}.${run.toLowerCase()}@nitrous.test`);
  // SAAS-08: a pilha tem a cobrança ligada (Asaas falso); o aviso deste fluxo é o da cobrança desligada
  await page.route("**/v1/plataforma/cobranca/estado", (r) => r.fulfill({ json: { estado: { modo: "desligada", variaveis_faltam: [], simulada: false, eventos_com_erro: 0, divergencias: 0 }, regua: { aviso_antes_dias: 3, aviso_depois_dias: 5, restringir_dias: 15 } } }));
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /^Cupons$/);
  await expect(page.getByRole("heading", { level: 1, name: "Cupons", exact: true })).toBeVisible();

  // erro do servidor abre no campo e leva o foco até ele
  await page.getByRole("button", { name: "Criar cupom" }).click();
  const criar = page.getByRole("dialog", { name: "Criar cupom" });
  // CON-69B: com vários campos recusados, digitar no primeiro não leva o foco ao seguinte no meio do número
  await criar.getByRole("button", { name: "Criar cupom" }).click();
  const percentual = criar.getByLabel("Percentual de desconto (%)");
  await expect(percentual).toBeFocused();
  await percentual.pressSequentially("10");
  await expect(percentual).toHaveValue("10");
  await expect(percentual).toBeFocused();
  await expect(criar.getByLabel("Duração em meses")).toHaveValue("");
  await criar.getByLabel("Percentual de desconto (%)").fill("150");
  await criar.getByLabel("Duração em meses").fill("3");
  await criar.getByLabel("Motivo").fill("cupom do teste de ponta a ponta");
  await criar.getByRole("button", { name: "Criar cupom" }).click();
  await expect(criar.getByLabel("Percentual de desconto (%)")).toBeFocused();
  await expect(criar.getByLabel("Percentual de desconto (%)")).toHaveAttribute("aria-invalid", "true");

  const codigo = `DESC-${sufixo}`;
  await criar.getByLabel("Percentual de desconto (%)").fill("12,5");
  await expect(criar.getByLabel("Percentual de desconto (%)")).not.toHaveAttribute("aria-invalid", "true");
  await criar.getByLabel("Código do cupom").fill(codigo.toLowerCase());
  await expect(criar.getByText("passam a valer quando a cobrança começar", { exact: false })).toBeVisible();
  await criar.getByRole("button", { name: "Criar cupom" }).click();

  const ficha = page.getByRole("dialog", { name: `Cupom ${codigo}` });
  await expect(ficha.getByText("12,5% de desconto na mensalidade por 3 meses")).toBeVisible();
  await expect(ficha.getByLabel("Link de cadastro")).toHaveValue(new RegExp(`/cadastro#cupom=${codigo}$`));

  await conferirLetra200(page, "ficha do cupom");
  await ficha.getByRole("button", { name: "Pausar cupom" }).click();
  const pausar = page.getByRole("dialog", { name: "Pausar cupom" });
  await pausar.getByLabel("Motivo").fill("pausa do teste de ponta a ponta");
  await pausar.getByRole("button", { name: "Pausar cupom" }).click();
  await expect(ficha.getByText("Pausado", { exact: true })).toBeVisible();
  await ficha.getByRole("button", { name: "Excluir cupom" }).click();
  const excluir = page.getByRole("dialog", { name: "Excluir cupom" });
  await excluir.getByLabel("Motivo").fill("exclusão do cupom nunca usado");
  await excluir.getByRole("button", { name: "Excluir cupom" }).click();
  await expect(page.getByRole("button", { name: `Abrir cupom ${codigo}` })).toHaveCount(0);

  // liberação sem pagamento: autenticador na criação e na aplicação
  await page.getByRole("button", { name: "Criar cupom" }).click();
  await criar.getByLabel("Benefício", { exact: true }).selectOption("liberacao");
  await criar.getByLabel("Plano liberado").selectOption("plus");
  await criar.getByRole("button", { name: "Sem prazo" }).click();
  await expect(criar.getByText("com os limites do plano aplicados", { exact: false })).toBeVisible();
  await expect(criar.getByLabel("Código do cupom")).toHaveCount(0);
  await criar.getByLabel("Empresas que podem usar").selectOption("todas");
  await criar.getByLabel("Parceiro").fill(sufixo);
  await criar.getByLabel("Motivo").fill("liberação do teste de ponta a ponta");
  await criar.getByLabel("Código do aplicativo autenticador").fill(await codigoDoDono(page, segredo));
  await criar.getByRole("button", { name: "Criar cupom" }).click();
  const liberacao = page.getByRole("dialog", { name: /^Cupom [A-Z2-9]{4}-[A-Z2-9]{4}-[A-Z2-9]{4}$/ });
  await expect(liberacao.getByText("Plano Plus sem pagamento, sem prazo")).toBeVisible();

  await liberacao.getByRole("button", { name: "Aplicar a uma empresa" }).click();
  const aplicar = page.getByRole("dialog", { name: "Aplicar cupom a uma empresa" });
  await aplicar.getByRole("button", { name: "Aplicar cupom" }).click();
  await expect(aplicar.getByText("Selecione a empresa.")).toBeVisible();
  await expect(aplicar.getByLabel("Empresa", { exact: true })).toBeFocused();
  await aplicar.getByLabel("Empresa", { exact: true }).fill(empresa);
  await aplicar.getByRole("radio", { name: empresa }).check();
  await aplicar.getByLabel("Código do aplicativo autenticador").fill(await codigoDoDono(page, segredo));
  await aplicar.getByLabel("Motivo").fill("empresa liberada no teste");
  await aplicar.getByRole("button", { name: "Aplicar cupom" }).click();
  await expect(liberacao.getByText("Aplicado pelo console", { exact: false })).toBeVisible();
  await expect(liberacao.getByText("Esgotado", { exact: true })).toBeVisible();
  await expect(liberacao.getByRole("button", { name: "Excluir cupom" })).toHaveCount(0);

  await liberacao.getByRole("button", { name: `Retirar benefício de ${empresa}` }).click();
  const retirar = page.getByRole("dialog", { name: "Retirar benefício" });
  await retirar.getByLabel("Motivo").fill("benefício retirado no teste");
  // CON-70D: quando o servidor não restaura a situação anterior, o aviso manda conferir a empresa
  await page.route("**/v1/plataforma/cupons/usos/*/retirar", async (r) => {
    const resposta = await r.fetch();
    await r.fulfill({ response: resposta, json: { ...(await resposta.json()), situacao_restaurada: false } });
  });
  await retirar.getByRole("button", { name: "Retirar benefício" }).click();
  await expect(page.getByText("Benefício retirado. A empresa foi alterada depois do cupom: confira o plano e o período de teste em Empresas.")).toBeVisible();
  await expect(liberacao.getByText("Benefício retirado em", { exact: false })).toBeVisible();
  await liberacao.getByRole("button", { name: "Fechar" }).click();

  await page.getByLabel("Buscar cupom").fill(sufixo);
  await expect(page.getByRole("button", { name: /^Abrir cupom / })).toHaveCount(1);
  // a busca fica no endereço
  await expect(page).toHaveURL(new RegExp(`#cupons\\?q=${sufixo}$`));
  await conferirLayout(page, info, "Cupons");
});

// Estados que o servidor de teste não produz: textos longos sem espaço, paginação, vazio e falha. Datas fixas.
const LONGO = "Parceiro-com-um-nome-muito-comprido-sem-espaço-para-quebrar-em-qualquer-ponto-da-tela";
const cupom = (n: number, extra: object = {}) => ({
  id: `00000000-0000-4000-8000-00000000000${n}`, codigo: `CODIGO-MUITO-COMPRIDO-DE-EXEMPLO-${n}`, tipo: "valor", descricao: "R$ 1.000.000,00 de desconto na mensalidade, sem prazo",
  valor: "1000000.00", sem_prazo: true, planos: [], valido_de: "2030-01-01", valido_ate: "2031-12-31", max_usos: 100000, usos: 99999, um_por_cnpj: true, publico: "novas",
  acumulavel: false, parceiro: LONGO, estado: "ativo", situacao: "ativo", versao: 1, link: `https://exemplo.nitrous.test/cadastro#cupom=CODIGO-${n}`, criado_em: "2030-01-01T12:00:00Z", ...extra,
});

test("cupons: textos longos, situações, lista vazia e falha de carga", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  let modo: "cheio" | "vazio" | "falha" = "cheio";
  await page.route(/\/v1\/plataforma\/cupons(\/resumo)?(\?.*)?$/, (r) => {
    if (modo === "falha") return r.fulfill(respostaProblema(500, "Erro", { detail: "Falha de exemplo" }));
    if (r.request().url().includes("/resumo")) return r.fulfill({ json: { ativos: 12345, empresas_com_cupom: 99999, liberadas_sem_pagamento: 3, vencem_em_7_dias: 2 } });
    const items = modo === "vazio" ? [] : [cupom(1), cupom(2, { situacao: "programado" }), cupom(3, { situacao: "vencido" }), cupom(4, { situacao: "pausado", estado: "pausado" })];
    return r.fulfill({ json: { items, total: modo === "vazio" ? 0 : 60, page: 1, per_page: 25 } });
  });
  await irPara(page, /^Cupons$/);
  await expect(page.getByText("Página 1 de 3")).toBeVisible();
  for (const s of ["Programado", "Vencido", "Pausado"]) await expect(page.getByRole("table").getByText(s, { exact: true })).toBeVisible();
  await expect(page.getByText("99.999 de 100.000").first()).toBeVisible();
  await conferirLayout(page, info, "Cupons: textos longos");
  await conferirLetra200(page, "lista de cupons");

  modo = "vazio";
  await irPara(page, /^Visão geral/);
  await irPara(page, /^Cupons$/);
  await expect(page.getByText("Nenhum cupom criado")).toBeVisible();
  modo = "falha";
  await irPara(page, /^Visão geral/);
  await irPara(page, /^Cupons$/);
  await expect(page.getByText("Falha de exemplo").first()).toBeVisible();
  await expect(page.getByRole("button", { name: "Tentar novamente" }).first()).toBeVisible();
});
