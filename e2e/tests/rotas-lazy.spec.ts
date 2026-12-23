import { expect, test } from "@playwright/test";
import { emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";
import { usarServidorDeDesenvolvimento } from "./helpers/ambiente";

// I-19: este spec importa /src/... (só existe no Vite dev); a CI serve o resto pelo build de produção.
usarServidorDeDesenvolvimento(test);

test("rotas lazy concluem Suspense sem erro de use no console", async ({
  browser,
}, info) => {
  const { page, erros } = await abrirPaginaVigiada(browser);
  try {
    await cadastrarEmpresa(page, "Teste de rotas lazy", emailUnico("lazy", info), { nome: "Admin Lazy" });
    // O cadastro prepara a sessão; observa todo console.error na navegação autenticada.
    page.on("console", (message) => {
      if (message.type() === "error") erros.push(message.text());
    });

    await page.goto("/fiscal/nfce");
    await expect(page.getByRole("heading", { level: 1 })).toContainText(
      "Notas do consumidor",
    );
    await page.goto("/vendas");
    await expect(page.getByRole("heading", { level: 1 })).toContainText(
      "Vendas",
    );
    expect(erros).toEqual([]);
  } finally {
    await page.close();
  }
});

test("importação rejeitada de rota lazy se recupera com um reload", async ({
  browser,
}, info) => {
  const { page, erros } = await abrirPaginaVigiada(browser);
  try {
    await cadastrarEmpresa(page, "Teste de importação lazy", emailUnico("reload", info), { nome: "Admin Reload" });

    // O primeiro pedido do módulo da tela falha (como numa publicação nova que trocou o arquivo); o seguinte passa.
    let pedidos = 0;
    let recusados = 0;
    await page.route("**/src/pages/fiscal/Notas.tsx*", (route) => {
      pedidos++;
      if (recusados === 0) {
        recusados++;
        return route.abort("failed");
      }
      return route.continue();
    });
    await page.goto("/fiscal/nfce");
    await expect(page.getByRole("heading", { level: 1 })).toContainText(
      "Notas do consumidor",
    );
    expect(recusados).toBe(1);
    expect(pedidos).toBeGreaterThanOrEqual(2);
    expect(erros.filter((e) => /\buse\b|Suspense/i.test(e))).toEqual([]);
  } finally {
    await page.close();
  }
});
