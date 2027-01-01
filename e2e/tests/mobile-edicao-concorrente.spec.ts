import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, SENHA, entrar } from "./helpers/empresa";
import { avisoDeErro } from "./helpers/aviso";
import { botaoSalvarCadastro } from "./helpers/cadastro";

test("avisa ao salvar uma edição obsoleta e permite recarregar o cadastro", async ({
  browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor,
}) => {
  const opcoes = { baseURL, viewport, isMobile, hasTouch, deviceScaleFactor };
  const primeira = await browser.newPage(opcoes);
  const segunda = await browser.newPage(opcoes);
  const email = `concorrencia.${crypto.randomUUID()}@nitrous.test`;
  try {
    await cadastrarEmpresa(primeira, "Loja Edições Concorrentes", email, { nome: "Admin Concorrência" });

    const login = await primeira.request.post("/v1/auth/login?modo=token", { data: { email, senha: SENHA } });
    expect(login.ok(), await login.text()).toBeTruthy();
    const { access_token } = await login.json();
    const cliente = await primeira.request.post("/v1/clientes", {
      headers: { Authorization: `Bearer ${access_token}` },
      data: { nome: "Cliente original", tipo_pessoa: "PF" },
    });
    expect(cliente.ok(), await cliente.text()).toBeTruthy();
    const { id } = await cliente.json();

    await entrar(segunda, email, { titulo: "Admin" });
    const ficha = `/cadastros/clientes/${id}`;
    await Promise.all([primeira.goto(ficha + "/editar"), segunda.goto(ficha + "/editar")]);
    for (const pagina of [primeira, segunda]) {
      await expect(pagina.getByTestId("nome")).toHaveValue("Cliente original");
    }

    await segunda.getByTestId("nome").fill("Edição da segunda página");
    await primeira.getByTestId("nome").fill("Edição da primeira página");
    await botaoSalvarCadastro(primeira).click();
    await expect(primeira.getByRole("heading", { level: 1 })).toContainText("Edição da primeira página");

    await botaoSalvarCadastro(segunda).click();
    const aviso = avisoDeErro(segunda, "Este registro mudou desde que você abriu. Recarregue para ver a versão atual.");
    await expect(aviso).toBeVisible();
    await expect(segunda.getByTestId("nome")).toHaveValue("Edição da segunda página");
    await aviso.getByRole("button", { name: "Recarregar" }).click();
    await expect(segunda.getByTestId("nome")).toHaveValue("Edição da primeira página");

    const headers = { Authorization: `Bearer ${access_token}` };
    const [unidades, lojas] = await Promise.all([
      primeira.request.get("/v1/unidades", { headers }),
      primeira.request.get("/v1/lojas", { headers }),
    ]);
    expect(unidades.ok(), await unidades.text()).toBeTruthy();
    const [unidade] = await unidades.json();
    expect(lojas.ok(), await lojas.text()).toBeTruthy();
    const [loja] = await lojas.json();
    const dadosProduto = { nome: "Produto original", unidade_id: unidade.id, valor_venda: "10", lojas: [{ loja_id: loja.id }] };
    const produto = await primeira.request.post("/v1/produtos", { headers, data: dadosProduto });
    expect(produto.ok(), await produto.text()).toBeTruthy();
    const { id: produtoId } = await produto.json();
    await segunda.goto(`/itens/produtos/${produtoId}/editar`);
    await expect(segunda.getByTestId("nome")).toHaveValue("Produto original");
    await segunda.getByTestId("nome").fill("Rascunho local do produto");
    const editado = await primeira.request.put(`/v1/produtos/${produtoId}`, {
      headers, data: { ...dadosProduto, nome: "Produto atualizado pela primeira página" },
    });
    expect(editado.ok(), await editado.text()).toBeTruthy();
    await segunda.getByTestId("fotos").setInputFiles({
      name: "foto.png",
      mimeType: "image/png",
      buffer: Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+b4ZkAAAAASUVORK5CYII=", "base64"),
    });
    await expect(aviso).toBeVisible();
    await expect(segunda.getByTestId("nome")).toHaveValue("Rascunho local do produto");
    await aviso.getByRole("button", { name: "Recarregar" }).click();
    await expect(segunda.getByTestId("nome")).toHaveValue("Produto atualizado pela primeira página");
  } finally {
    await Promise.all([primeira.close(), segunda.close()]);
  }
});
