// api:ok TEST-56: o cadastro por token usa o e-mail fixo por perfil (dono.<perfil>), que o arquivo da rodada guarda
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { cadastrar, codigoDoDono, conferirLayout, criarDono, entrarNoConsole, irPara, descartarPreenchido } from "./helpers/console";
import { emTodasAsLarguras } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// SAAS-01B: planos e módulos no console do dono, com a API de verdade. O catálogo é comum aos seis perfis: cada um cria os próprios planos
// (código e nome únicos) e os exclui no fim; nos serviços de fábrica só grava os mesmos valores.
const run = Date.now().toString(36);

const cartao = (page: Page, nome: string) => page.locator("li.pl-cartao").filter({ has: page.getByRole("heading", { name: nome, exact: true }) });
const janela = (page: Page, nome: string | RegExp) => page.getByRole("dialog", { name: nome });

/** Capturas para a revisão, guardadas pela rodada em «telas-<perfil>». Só no perfil de mouse, que redimensiona a janela à vontade. */
async function fotos(page: Page, info: TestInfo, nome: string, inteira = true) {
  if (info.project.use.hasTouch) return;
  await emTodasAsLarguras(page, async ({ width, tema }) => {
    const path = `test-results/telas/planos-${nome}-${width}-${tema}.png`;
    await page.screenshot({ path, fullPage: inteira, animations: "disabled" });
    await info.attach(`${nome}-${width}-${tema}`, { path, contentType: "image/png" });
  }, { larguras: [1366, 820, 390] });
}

test("planos: criar, duplicar, alterar, aplicar condições atuais, arquivar e excluir com transferência", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  const sufixo = `${info.project.name.replace(/\W/g, "")}_${run}`;
  const rede = `Rede ${info.project.name} ${run}`;
  const filial = `Filial ${info.project.name} ${run}`;
  const empresa = `Planos Console ${info.project.name} ${run}`;
  await cadastrar(request, empresa, `planos.console.${info.project.name}.${run}@nitrous.test`);
  await entrarNoConsole(page, email, segredo);

  await irPara(page, /^Planos$/);
  await expect(page.getByRole("heading", { level: 1, name: "Planos" })).toBeVisible();
  await expect(cartao(page, "Essencial").getByText("Plano dos cadastros novos.")).toBeVisible();
  await expect(cartao(page, "Essencial").getByRole("button", { name: /^(Excluir|Arquivar)/ })).toHaveCount(0);

  // criar: as recusas da tela e do servidor marcam o campo e levam o foco até ele
  await page.getByRole("button", { name: "Novo plano" }).click();
  const novo = janela(page, "Novo plano");
  const salvar = novo.getByRole("button", { name: "Salvar" });
  // no celular a janela larga ocupa a largura toda
  const largura = page.viewportSize()!.width;
  if (largura <= 639) await expect.poll(async () => Math.round((await novo.boundingBox())!.width)).toBe(largura);
  await salvar.click();
  await expect(novo.getByLabel(/^Motivo/)).toBeFocused();
  await expect(novo.getByText("Informe o motivo, com pelo menos 10 caracteres.")).toBeVisible();
  await novo.getByLabel(/^Motivo/).fill("plano criado pelo teste de ponta a ponta");
  await novo.getByLabel("Código").fill("essencial");
  await novo.getByLabel("Nome", { exact: true }).fill(rede);
  await salvar.click();
  await expect(novo.getByLabel("Código")).toBeFocused();
  await expect(novo.getByText("Este código já está em uso.")).toBeVisible();
  await novo.getByLabel("Código").fill(`r_${sufixo}`);
  await novo.getByLabel("Nome", { exact: true }).fill(rede);
  // sem nenhum serviço o plano valeria como «todos os módulos»: a escolha é explícita
  await salvar.click();
  await expect(novo.getByText("Selecione «Todos os serviços» ou pelo menos um serviço.")).toBeVisible();
  await expect(novo.getByRole("checkbox", { name: "Todos os serviços" })).toBeFocused();
  await novo.getByRole("checkbox", { name: "Todos os serviços" }).check();
  await novo.getByLabel("Nome", { exact: true }).fill("Essencial");
  await salvar.click();
  await expect(novo.getByLabel("Nome", { exact: true })).toBeFocused();
  await expect(novo.getByLabel("Nome", { exact: true })).toHaveAttribute("aria-invalid", "true");
  await novo.getByLabel("Nome", { exact: true }).fill(rede);
  await novo.getByLabel("Mensalidade em reais").fill("abc");
  await salvar.click();
  await expect(novo.getByLabel("Mensalidade em reais")).toBeFocused();
  await expect(novo.getByLabel("Mensalidade em reais")).toHaveAttribute("aria-invalid", "true");
  await novo.getByLabel("Mensalidade em reais").fill("");
  await novo.getByLabel("Usuários").fill("5");
  await novo.getByLabel("Lojas").fill("2");
  await conferirLayout(page, info, "planos-novo");
  await salvar.click();
  await expect(page.getByText("Plano salvo", { exact: true })).toBeVisible();
  await expect(cartao(page, rede).getByText("Preço não definido")).toBeVisible();
  await expect(cartao(page, rede).getByText("5 usuários · 2 lojas")).toBeVisible();

  // duplicar
  await page.getByRole("button", { name: `Duplicar ${rede}` }).click();
  const dup = janela(page, `Duplicar ${rede}`);
  await dup.getByLabel("Código do plano novo").fill(`f_${sufixo}`);
  await dup.getByLabel("Nome do plano novo").fill(filial);
  await dup.getByLabel(/^Motivo/).fill("cópia para uma segunda rede");
  await dup.getByRole("button", { name: "Duplicar plano" }).click();
  await expect(page.getByText("Plano duplicado", { exact: true })).toBeVisible();
  await expect(cartao(page, filial)).toBeVisible();

  // a empresa passa para a cópia
  await irPara(page, /^Empresas$/);
  await page.getByRole("searchbox", { name: "Buscar empresa" }).fill(empresa);
  await page.getByRole("row", { name: new RegExp(`Abrir ${empresa}`) }).click();
  const ficha = janela(page, new RegExp(empresa));
  await ficha.getByRole("button", { name: "Alterar plano" }).click();
  const troca = janela(page, "Alterar o plano");
  await troca.getByLabel("Novo plano").selectOption({ label: filial });
  await troca.getByLabel(/Motivo/).fill("contratou o plano da segunda rede");
  await troca.getByRole("button", { name: "Alterar plano" }).click();
  await expect(page.getByText("Plano alterado", { exact: true })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(ficha).toBeHidden();

  // alterar o preço: a prévia aparece antes de gravar e a empresa mantém o que contratou
  await irPara(page, /^Planos$/);
  await page.getByRole("button", { name: `Editar ${filial}` }).click();
  const editar = janela(page, `Editar ${filial}`);
  await editar.getByLabel("Mensalidade em reais").fill("150,00");
  await editar.getByLabel(/^Motivo/).fill("primeiro preço deste plano");
  await editar.getByRole("button", { name: "Salvar" }).click();
  await expect(editar.getByRole("heading", { name: "Empresas afetadas (1)" })).toBeVisible();
  await expect(editar.getByText(empresa)).toBeVisible();
  await expect(editar.getByText("Mantém as condições atuais")).toBeVisible();
  await conferirLayout(page, info, "planos-previa");
  await fotos(page, info, "janela-do-plano", false);
  await editar.getByRole("button", { name: "Confirmar e salvar" }).click();
  await expect(page.getByText("Plano salvo", { exact: true })).toBeVisible();
  await expect(cartao(page, filial).getByText("R$ 150,00")).toBeVisible();
  await expect(cartao(page, filial).getByText("1 empresa mantém condições anteriores.")).toBeVisible();

  await fotos(page, info, "tela");

  // «Custos» explica as condições anteriores e permite aplicar as atuais, com confirmação
  await irPara(page, /Custos e margem/);
  await expect(page.getByRole("button", { name: `Aplicar condições atuais: ${filial}` })).toBeVisible();
  await fotos(page, info, "custos");
  await page.getByRole("button", { name: `Aplicar condições atuais: ${filial}` }).click();
  const realinhar = janela(page, `Aplicar condições atuais: ${filial}`);
  await expect(realinhar.getByText(empresa)).toBeVisible();
  await expect(realinhar.getByText(/Mensalidade: de sem preço para R\$\s150,00/)).toBeVisible();
  await realinhar.getByLabel(/^Motivo/).fill("cliente passou a pagar o preço novo");
  const aplicar = realinhar.getByRole("button", { name: "Aplicar condições atuais" });
  await aplicar.click();
  await expect(realinhar.getByRole("checkbox", { name: /^Confirmo/ })).toBeFocused();
  await realinhar.getByRole("checkbox", { name: /^Confirmo/ }).check();
  await conferirLayout(page, info, "planos-realinhar");
  await aplicar.click();
  await expect(page.getByText("Condições atuais aplicadas", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: `Aplicar condições atuais: ${filial}` })).toHaveCount(0);
  await expect(page.getByRole("heading", { level: 1, name: "Custos e margem" })).toBeFocused();

  // arquivar e reativar
  await irPara(page, /^Planos$/);
  // a redução de preço aparece com os dois valores; a janela é fechada sem salvar
  await page.getByRole("button", { name: `Editar ${filial}` }).click();
  await editar.getByLabel("Mensalidade em reais").fill("100,00");
  await editar.getByLabel("As novas condições valem para").selectOption("todos");
  await editar.getByLabel(/^Motivo/).fill("conferência da prévia de redução");
  await editar.getByRole("button", { name: "Salvar" }).click();
  await expect(editar.locator(".pl-afetadas").getByText(/Mensalidade: Redução de R\$\s150,00 para R\$\s100,00/)).toBeVisible();
  // CON-69B: com dados digitados, o Esc pergunta; «Continuar preenchendo» mantém o que estava
  await page.keyboard.press("Escape");
  const pergunta = editar.getByRole("alertdialog", { name: "Descartar o que foi preenchido?" });
  await pergunta.getByRole("button", { name: "Continuar preenchendo" }).click();
  await expect(pergunta).toBeHidden();
  await expect(editar.getByLabel("Mensalidade em reais")).toHaveValue("100,00");
  // o botão voltar também pergunta: «Continuar preenchendo» mantém o endereço e o digitado
  const endereco = page.url();
  await page.goBack();
  await expect(pergunta).toBeVisible();
  await expect(page).toHaveURL(endereco);
  await pergunta.getByRole("button", { name: "Continuar preenchendo" }).click();
  await expect(editar.getByLabel("Mensalidade em reais")).toHaveValue("100,00");
  await page.goBack();
  await descartarPreenchido(editar);
  await expect(editar).toBeHidden();
  await expect(page).not.toHaveURL(endereco);
  await irPara(page, /^Planos$/);
  // com «Descartar» pelo Esc, a tela continua
  await page.getByRole("button", { name: `Editar ${filial}` }).click();
  await editar.getByLabel("Mensalidade em reais").fill("101,00");
  await page.keyboard.press("Escape");
  await descartarPreenchido(editar);
  await expect(editar).toBeHidden();
  // «Todos os contratos» sem mudar as condições: a marca de destaque é salva mesmo assim
  for (const marcado of [true, false]) {
    await page.getByRole("button", { name: `Editar ${filial}` }).click();
    await editar.getByRole("checkbox", { name: "Plano em destaque" }).setChecked(marcado);
    await editar.getByLabel("As novas condições valem para").selectOption("todos");
    await editar.getByLabel(/^Motivo/).fill("conferência do destaque do plano");
    await editar.getByRole("button", { name: "Salvar" }).click();
    await expect(page.getByText("Plano salvo, sem alteração nas condições.").last()).toBeVisible();
    await expect(editar).toBeHidden();
    await page.getByRole("button", { name: `Editar ${filial}` }).click();
    await expect(editar.getByRole("checkbox", { name: "Plano em destaque" })).toBeChecked({ checked: marcado });
    await page.keyboard.press("Escape");
    await expect(editar).toBeHidden();
  }
  for (const [botao, confirma, aviso, chip] of [
    ["Arquivar", "Arquivar plano", "Plano arquivado", "Arquivado"],
    ["Reativar", "Reativar plano", "Plano reativado", "Disponível"],
  ]) {
    await page.getByRole("button", { name: `${botao} ${filial}` }).click();
    const m = janela(page, `${botao} ${filial}`);
    await m.getByLabel(/^Motivo/).fill("conferência da oferta do plano");
    await m.getByRole("button", { name: confirma }).click();
    await expect(page.getByText(aviso, { exact: true })).toBeVisible();
    await expect(cartao(page, filial).getByText(chip, { exact: true })).toBeVisible();
  }

  // excluir com empresa: transferência, confirmação da redução e código do aplicativo
  for (const [plano, destino] of [[filial, rede], [rede, "Essencial"]]) {
    await page.getByRole("button", { name: `Excluir ${plano}` }).click();
    const m = janela(page, `Excluir ${plano}`);
    const confirmar = m.getByRole("button", { name: "Transferir e excluir" });
    await m.getByLabel("Transferir as empresas para").selectOption({ label: destino });
    await expect(m.getByText(empresa)).toBeVisible();
    await m.getByLabel(/^Motivo/).fill("plano encerrado pelo teste");
    // as duas passagens pioram algo (a primeira retira o preço; a segunda reduz usuários): a confirmação é exigida
    await m.getByRole("checkbox", { name: /^Confirmo/ }).check();
    await m.getByLabel("Código do aplicativo autenticador").fill(await codigoDoDono(page, segredo));
    await conferirLayout(page, info, "planos-excluir");
    await confirmar.click();
    await expect(page.getByText("Plano excluído", { exact: true })).toBeVisible();
    await expect(cartao(page, plano)).toHaveCount(0);
    await expect(page.getByRole("heading", { level: 1, name: "Planos" })).toBeFocused();
  }

  // serviços: código repetido não sobrescreve; gravar um serviço sem alterar nada
  await page.getByRole("button", { name: "Novo serviço" }).click();
  const servico = janela(page, "Novo serviço");
  await servico.getByLabel("Código").fill("fiscal");
  await servico.getByLabel("Nome", { exact: true }).fill(`Serviço ${sufixo}`);
  await servico.getByLabel(/^Motivo/).fill("serviço com código já usado");
  await servico.getByRole("button", { name: "Salvar" }).click();
  await expect(servico.getByLabel("Código")).toBeFocused();
  await page.keyboard.press("Escape");
  await descartarPreenchido(servico);
  await page.getByRole("button", { name: /^Editar serviço / }).first().click();
  const existente = janela(page, /^Editar /);
  await existente.getByLabel(/^Motivo/).fill("conferência sem alteração de valores");
  await existente.getByRole("button", { name: "Salvar" }).click();
  await expect(page.getByText("Serviço salvo", { exact: true })).toBeVisible();

  await irPara(page, /Registro de auditoria/);
  for (const t of ["Plano excluído", "Condições atuais aplicadas ao plano", "Plano duplicado"]) await expect(page.getByText(t, { exact: true }).first()).toBeVisible();
});
