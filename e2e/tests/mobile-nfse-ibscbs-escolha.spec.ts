import { expect, test, type Browser, type Page } from "@playwright/test";
import { conferirAlturaDeToque, verificaLayout } from "./helpers/layout";
import { confirmarEnvio } from "./helpers/confirmar-envio";
import { apiLogada, cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { cnpjUnico, configFiscal, configNfse } from "./helpers/nfse";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { fecharSemErros, vigiarErrosDaPagina } from "./helpers/erros-pagina";
import { DIA_FISCAL } from "./datas";

// X-12b: escolha do cIndOp e do cClassTrib do IBS/CBS na NFS-e quando o NBS tem mais de uma combinação válida.
// Roda no desktop e em todos os perfis de toque (mobile-*.spec.ts). Emissor simulado: nada vai à Sefin.

const run = Date.now().toString(36);
const NBS_AMBIGUO = "101011100";
const NBS_UNICO = "101021200";
const configNFSe = configNfse({ ibscbsModo: "emitir" });

type Opcao = { indicador_operacao: string; classificacao: string; tipo_operacao: string };

test.describe.serial("NFS-e: escolha do IBS/CBS", () => {
  let page: Page;
  let h: Record<string, string> = {};
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let opcoes: Opcao[] = [];
  let toque = false;
  let celular = false;
  let erros: string[];
  const valor = (o: Opcao) => `${o.indicador_operacao}|${o.classificacao}`;
  const select = () => page.getByTestId("nfse-ibscbs-select");

  test.beforeAll(async ({ browser }: { browser: Browser }) => {
    const p = perfil(test.info());
    toque = p.toque;
    celular = p.celular;
    const ctx = await contextoDoPerfil(browser, test.info(), { desktop: true });
    page = await ctx.newPage();
    ({ erros } = vigiarErrosDaPagina(page));
  });
  test.afterAll(async () => {
    await fecharSemErros(page, erros);
  });

  test("a escolha aparece só para NBS ambíguo e a nota exige uma combinação válida para emitir", async () => {
    const email = emailUnico("nfse-ibs", test.info());
    await cadastrarEmpresa(page, `Serviços IBS ${run} ${test.info().project.name}`, email, { nome: "Admin IBS" });
    api = await apiLogada(page.request, email, { senha: SENHA });
    h = api.cabecalho;
    await api.chamar("PUT", "/fiscal/config", configFiscal("Serviços IBS Ltda", "Serviços IBS", cnpjUnico()));
    await api.chamar("PUT", "/fiscal/nfse/config", configNFSe);

    const op = await api.get(`/fiscal/nfse/ibscbs/opcoes?nbs=${NBS_AMBIGUO}&data=${DIA_FISCAL}`);
    expect(op.escolha_obrigatoria).toBe(true);
    opcoes = op.opcoes;
    expect(opcoes.length).toBeGreaterThan(1);

    await page.goto("/fiscal/nfse");
    await page.getByTestId("nova-nfse").first().click();
    await expect(page.getByRole("heading", { level: 1, name: "Nova NFS-e" })).toBeVisible();
    // as combinações valem na data da nota: fixa, e não a que o formulário traz
    await page.getByLabel("Data e hora de emissão").fill(`${DIA_FISCAL}T10:00`);
    if (celular) await page.getByRole("tab", { name: "Serviço" }).click();
    await page.getByTestId("nfse-descricao").fill("Serviço com NBS ambíguo");
    await page.getByTestId("nfse-codigo").fill("010101");
    if (celular) await page.getByRole("tab", { name: "Valores" }).click();
    await page.getByTestId("nfse-valor").fill("100,00");
    if (celular) await page.getByRole("tab", { name: "Serviço" }).click();
    // Sem NBS ou com NBS de combinação única: a tela não muda (nenhum campo novo).
    await expect(select()).toHaveCount(0);
    await page.getByLabel("Código NBS").fill(NBS_UNICO);
    await expect(page.getByTestId("avisos-form")).not.toContainText("Para emitir falta");
    await expect(select()).toHaveCount(0);

    // NBS ambíguo: a escolha aparece, o aviso trava o emitir e a lista traz todas as combinações.
    await page.getByLabel("Código NBS").fill(NBS_AMBIGUO);
    await expect(select()).toBeVisible();
    await expect(select().locator("option")).toHaveCount(opcoes.length + 1);
    await expect(page.getByTestId("avisos-form")).toContainText("combinações de cIndOp e cClassTrib");
    await expect(page.getByTestId("salvar-emitir-nfse")).toBeDisabled();
    await verificaLayout(page, { navegacao: ".asst-nao-existe" });

    // Escolhendo, o aviso some, o detalhe da combinação aparece e o campo cabe na tela.
    // uma combinação que o NBS único não aceita (algumas combinações valem para os dois NBS)
    const unica: Opcao = (await api.get(`/fiscal/nfse/ibscbs/opcoes?nbs=${NBS_UNICO}&data=${DIA_FISCAL}`)).opcoes[0];
    const escolha = opcoes.filter((o) => valor(o) !== valor(unica)).pop()!;
    await select().selectOption(valor(escolha));
    await expect(page.getByTestId("avisos-form")).not.toContainText("Para emitir falta");
    await expect(page.getByTestId("nfse-ibscbs-detalhe")).toContainText("Incidência");
    await verificaLayout(page, { navegacao: ".asst-nao-existe" });
    if (toque) {
      const b = await select().boundingBox();
      conferirAlturaDeToque(b!.height);
      expect(await select().evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
    }

    // Trocar o NBS para um de combinação única limpa a escolha (ela não vale mais) e o campo some.
    await page.getByLabel("Código NBS").fill(NBS_UNICO);
    await expect(select()).toHaveCount(0);
    await page.getByLabel("Código NBS").fill(NBS_AMBIGUO);
    await expect(select()).toBeVisible();
    await expect(select()).toHaveValue("");
    await select().selectOption(valor(escolha));

    await page.getByTestId("salvar-nfse").click();
    if (celular) {
      // CEL-15B: no celular a situação aparece no subtítulo do Topo e emitir pede confirmação com trava de 500 ms
      await expect(page.locator(".cel-topo")).toContainText("Em aberto");
      await page.getByTestId("emitir-nfse").click();
      await confirmarEnvio(page, /^Emitir a NFS-e nº \d+\?$/, "Emitir");
      await expect(page.locator(".cel-topo")).toContainText("Aprovada", { timeout: 40_000 });
    } else {
      await expect(page.getByRole("heading", { level: 1 })).toContainText("Em aberto");
      await page.getByTestId("emitir-nfse").click();
      await expect(page.getByRole("heading", { level: 1 })).toContainText("Aprovada", { timeout: 40_000 });
    }
    const lista = await api.get("/fiscal/nfse?per_page=5");
    const id = lista.items[0].id as string;
    const nota = await api.get(`/fiscal/nfse/${id}`);
    expect(nota).toMatchObject({ competencia: DIA_FISCAL, ibscbs_ind_op: escolha.indicador_operacao, ibscbs_class_trib: escolha.classificacao });
    const xml = await (await page.request.get(`/v1/fiscal/nfse/${id}/xml`, { headers: h })).text();
    expect(xml).toContain(`<cIndOp>${escolha.indicador_operacao}</cIndOp>`);
    expect(xml).toContain(`<cClassTrib>${escolha.classificacao}</cClassTrib>`);
  });

  test("atividade guarda a escolha padrão e a nota herda e pode trocar", async () => {
    const padrao = opcoes[0];
    const outra = opcoes[opcoes.length - 1];
    await page.goto("/fiscal/nfse/atividades");
    await page.getByTestId("nova-atividade").click();
    await page.getByTestId("atividade-nome").fill(`Serviço IBS ${run}`);
    await page.getByTestId("atividade-codigo").fill("010101");
    await page.getByLabel("Código NBS").fill(NBS_AMBIGUO);
    const sel = page.getByTestId("atividade-ibscbs-select");
    await expect(sel).toBeVisible();
    await verificaLayout(page, { navegacao: ".asst-nao-existe" });
    await sel.selectOption(valor(padrao));
    await page.getByTestId("salvar-atividade").click();
    await expect(page.getByTestId("linha-atividade")).toHaveCount(1);
    const ativ = (await api.get("/fiscal/nfse/atividades")).items.find((a: { nome: string }) => a.nome === `Serviço IBS ${run}`);
    expect(ativ).toMatchObject({ ibscbs_ind_op: padrao.indicador_operacao, ibscbs_class_trib: padrao.classificacao });

    await page.goto("/fiscal/nfse");
    // no celular a lista com notas cria pela barra de baixo («Nova nota»)
    await (celular ? page.locator(".cs-barra").getByText("Nova nota") : page.getByTestId("nova-nfse").first()).click();
    await page.getByLabel("Data e hora de emissão").fill(`${DIA_FISCAL}T11:00`); // depois da primeira: fica no topo da lista
    if (celular) await page.getByRole("tab", { name: "Serviço" }).click();
    await page.getByTestId("nfse-descricao").fill("Nota com padrão da atividade");
    if (celular) await page.getByRole("tab", { name: "Valores" }).click();
    await page.getByTestId("nfse-valor").fill("50,00");
    if (celular) await page.getByRole("tab", { name: "Serviço" }).click();
    await page.getByTestId("nfse-atividade").selectOption({ label: `Serviço IBS ${run}` });
    await expect(select()).toHaveValue(valor(padrao));
    await expect(page.getByTestId("avisos-form")).not.toContainText("Para emitir falta");
    // a nota troca a escolha
    await select().selectOption(valor(outra));
    await page.getByTestId("salvar-nfse").click();
    if (celular) {
      await expect(page.locator(".cel-topo")).toContainText("Em aberto");
    } else {
      await expect(page.getByRole("heading", { level: 1 })).toContainText("Em aberto");
    }
    const lista = await api.get("/fiscal/nfse?per_page=5");
    const nota = await api.get(`/fiscal/nfse/${lista.items[0].id}`);
    expect(nota).toMatchObject({ ibscbs_ind_op: outra.indicador_operacao, ibscbs_class_trib: outra.classificacao });
  });
});
