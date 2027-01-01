import { expect, test, type Page } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { TEMPO } from "./helpers/tempos";

// CD-25: tela «Ideias e novas funções» do console do dono. O servidor de teste não tem token do GitHub: o primeiro roteiro usa a API de
// verdade; os estados que dependem de issues são simulados no navegador.

const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");
const OGG = Buffer.from("OggS\0\x02audio de teste");
const TITULO_LONGO = "Etiqueta com código de barras e preço promocional-sem-nenhum-espaco-para-quebrar-a-linha-na-tela-do-celular";
const MOTIVO = "Pedido ouvido em atendimento";

async function abrirTela(page: Page) {
  await irPara(page, /^Ideias e novas funções$/);
  await expect(page.getByRole("heading", { level: 1, name: "Ideias e novas funções", exact: true })).toBeVisible();
}

const coluna = (page: Page, nome: RegExp) => page.getByRole("region", { name: nome });
const janela = (page: Page, nome: string) => page.getByRole("dialog", { name: nome, exact: true });

// colunas lado a lado no computador e empilhadas no celular
async function conferirColunas(page: Page) {
  const [a, b] = await Promise.all([coluna(page, /^Sugestões recebidas/).boundingBox(), coluna(page, /^Em análise/).boundingBox()]);
  const largura = page.viewportSize()!.width;
  if (largura <= 639) expect(b!.y).toBeGreaterThan(a!.y + a!.height - 1);
  else if (largura >= 1280) expect(Math.abs(a!.y - b!.y)).toBeLessThan(2);
}

test("registra a ideia com anexos, edita, move de coluna e informa que a aprovação precisa da variável", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await abrirTela(page);
  await expect(page.getByText("GitHub não configurado")).toBeVisible();

  const titulo = `${TITULO_LONGO} ${info.project.name} ${Date.now().toString(36)}`.slice(-110).trim(); // o servidor apara o título; o corte pode cair num espaço
  await page.getByRole("button", { name: "Enviar ideia", exact: true }).click();
  const nova = janela(page, "Enviar ideia");
  await nova.getByRole("button", { name: "Enviar ideia" }).click();
  await expect(nova.getByText("Informe um título com pelo menos 3 caracteres.")).toBeVisible();
  await expect(nova.getByLabel("Título")).toBeFocused();
  await nova.getByLabel("Título").fill(titulo);
  await nova.getByLabel("Descrição (opcional)").fill("Imprimir a etiqueta direto do cadastro do produto.");
  await nova.getByLabel("Imagem (opcional, até 3 MB)").setInputFiles({ name: "tela.png", mimeType: "image/png", buffer: PNG });
  await nova.getByLabel("Áudio (opcional, até 3 MB)").setInputFiles({ name: "voz.ogg", mimeType: "audio/ogg", buffer: Buffer.from("isto não é um áudio") });
  await nova.getByLabel(/^Motivo/).fill(MOTIVO);
  await nova.getByRole("button", { name: "Enviar ideia" }).click();
  await expect(nova.getByText("Envie um áudio MP3, M4A, OGG, WAV ou WebM.").first()).toBeVisible();
  await nova.getByLabel("Áudio (opcional, até 3 MB)").setInputFiles({ name: "voz.ogg", mimeType: "audio/ogg", buffer: OGG });
  await nova.getByRole("button", { name: "Enviar ideia" }).click();
  await expect(nova).toBeHidden();

  const sugeridas = coluna(page, /^Sugestões recebidas/);
  await expect(sugeridas.getByText(titulo)).toBeVisible();
  await conferirColunas(page);
  await conferirLayout(page, info, "Quadro de ideias");

  await sugeridas.getByRole("button", { name: new RegExp(`^${titulo}`) }).click();
  const ficha = page.getByRole("dialog");
  await expect(ficha.getByText("Imprimir a etiqueta direto do cadastro do produto.")).toBeVisible();
  await expect(ficha.getByLabel("Áudio da ideia")).toHaveAttribute("src", /^blob:/);
  await expect(ficha.getByRole("button", { name: "Aprovar ideia" })).toBeDisabled();
  await expect(ficha.getByText(/exige a variável NITROUS_GITHUB_ISSUES_TOKEN/)).toBeVisible();
  await ficha.getByRole("button", { name: "Ver imagem" }).click();
  const imagem = janela(page, "Imagem da ideia");
  await expect(imagem.getByRole("img", { name: "Imagem enviada com a ideia" })).toBeVisible();
  await imagem.getByRole("button", { name: "Fechar" }).click();

  await ficha.getByRole("button", { name: "Editar ideia" }).click();
  const editar = janela(page, "Editar ideia");
  await editar.getByLabel("Esforço estimado").selectOption("medio");
  await editar.getByLabel("Empresas que pediram").fill(`Dono ${info.project.name}`);
  await editar.getByRole("button", { name: new RegExp(`^Adicionar Dono ${info.project.name}`) }).first().click();
  await editar.getByLabel(/^Motivo/).fill(MOTIVO);
  await editar.getByRole("button", { name: "Salvar ideia" }).click();
  await expect(editar).toBeHidden();
  await expect(ficha.getByText("Esforço: médio")).toBeVisible();
  await ficha.getByRole("button", { name: "Fechar", exact: true }).click();
  await expect(sugeridas.getByText(/1 empresa pediu · esforço médio/).first()).toBeVisible();

  // o menu funciona pelo teclado, sem arrastar
  await sugeridas.getByRole("button", { name: `Mover ideia: ${titulo}` }).press("Enter");
  const mover = janela(page, "Mover ideia");
  await expect(mover.getByRole("option", { name: "Aprovadas" })).toHaveCount(0);
  await mover.getByLabel("Coluna de destino").selectOption("em_analise");
  await mover.getByLabel(/^Motivo/).fill(MOTIVO);
  await mover.getByRole("button", { name: "Mover ideia" }).click();
  await expect(mover).toBeHidden();
  await expect(coluna(page, /^Em análise/).getByText(titulo)).toBeVisible();
  await expect(sugeridas.getByText(titulo)).toHaveCount(0);
});

const ideia = (id: string, titulo: string, coluna: string, extra: Record<string, unknown> = {}) => ({
  id, titulo, coluna, esforco: "", valor: "", empresas: 0, origem: "console", tem_imagem: false, tem_audio: false, issue_encerrada: false,
  versao: 1, criada_em: "2026-12-01T12:00:00Z", ...extra,
});

test("mostra a construção e a publicação, a resposta do orquestrador, o GitHub sem resposta e a versão antiga", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);

  const itens = [
    ideia("a", "Pix Automático na mensalidade", "em_analise"),
    ideia("b", "Financeiro no celular", "em_construcao", { issue: 409, url: "https://github.com/exemplo/repo/issues/409", origem: "github" }),
    ideia("c", "Busca pelo som do nome", "no_ar", { issue: 402 }),
    ideia("d", "Ideia antiga", "descartada", { issue_encerrada: true }),
  ];
  let disponivel = true;
  let leituras = 0;
  await page.route("**/v1/plataforma/ideias", (rota) => {
    leituras++;
    return rota.fulfill({ json: { configurado: true, disponivel, repo: "exemplo/repo", atualizado_em: "2026-12-01T12:00:00Z", truncada: false, itens } });
  });
  await page.route("**/v1/plataforma/ideias/*", (rota) => {
    const item = itens.find((i) => rota.request().url().endsWith("/" + i.id))!;
    return rota.fulfill({
      json: { ...item, texto: "Texto da ideia de teste.", quem_pediu: [], respostas_disponiveis: true,
        respostas: item.id === "b" ? [{ autor: "orquestrador", corpo: "Viável. Cabe em um lote.", criado_em: "2026-12-01T13:00:00Z" }] : [] },
    });
  });
  await page.route("**/v1/plataforma/ideias/a/mover", (rota) => rota.fulfill({
    status: 409, json: { status: 409, code: "versao_desatualizada", detail: "Esta ideia foi alterada em outra janela. Feche esta janela e abra a ideia novamente para ver a versão atual." },
  }));

  await abrirTela(page);
  await expect(coluna(page, /^Em construção/).getByText("Financeiro no celular")).toBeVisible();
  await expect(coluna(page, /^No ar/).getByText("Busca pelo som do nome")).toBeVisible();
  await expect(coluna(page, /^Aprovadas/).getByText("Nenhuma ideia nesta coluna.")).toBeVisible();
  // em construção e no ar não se movem à mão
  await expect(page.getByRole("button", { name: "Mover ideia: Financeiro no celular" })).toHaveCount(0);
  await page.getByText("Ideias descartadas (1)").click();
  await expect(page.getByText("Issue encerrada sem publicação")).toBeVisible();
  await conferirLayout(page, info, "Quadro com issues");

  await coluna(page, /^Em construção/).getByRole("button", { name: /^Financeiro no celular/ }).click();
  const ficha = page.getByRole("dialog");
  await expect(ficha.getByText("Viável. Cabe em um lote.")).toBeVisible();
  await expect(ficha.getByRole("link", { name: "Abrir a issue nº 409" })).toBeVisible();
  await expect(ficha.getByText("A coluna segue as etiquetas da issue no GitHub.")).toBeVisible();
  await expect(ficha.getByRole("button", { name: "Aprovar ideia" })).toHaveCount(0);
  await ficha.getByRole("button", { name: "Fechar", exact: true }).click();

  await page.getByRole("button", { name: "Mover ideia: Pix Automático na mensalidade" }).click();
  const mover = janela(page, "Mover ideia");
  await mover.getByLabel("Coluna de destino").selectOption("aprovada");
  await expect(mover.getByText("A aprovação abre uma issue no GitHub.", { exact: false })).toBeVisible();
  await mover.getByLabel(/^Motivo/).fill(MOTIVO);
  const antes = leituras;
  disponivel = false;
  await mover.getByRole("button", { name: "Aprovar ideia" }).click();
  await expect(mover.getByRole("alert")).toContainText("alterada em outra janela");
  // a versão antiga faz o quadro ser lido de novo
  await expect.poll(() => leituras).toBeGreaterThan(antes);
  await mover.getByRole("button", { name: "Cancelar" }).click();
  await expect(page.getByText("GitHub sem resposta")).toBeVisible();
  await expect(page.getByText(/mostram a leitura de/)).toBeVisible();
});
