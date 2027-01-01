import { expect, test } from "@playwright/test";
import { bloquear, inclui, liberar } from "../../apps/web/src/lib/permissoes";

const catalogo = ["cadastros.clientes.ver", "cadastros.clientes.editar", "vendas.pedidos.ver", "vendas.pedidos.editar", "estoque.ver"];

test("liberar mantém os curingas como estão", () => {
  expect(liberar(["*"], ["vendas.pedidos.ver"])).toEqual(["*"]);
  expect(liberar(["vendas.*"], ["vendas.pedidos.ver", "estoque.ver"])).toEqual(["vendas.*", "estoque.ver"]);
  expect(liberar([], ["estoque.ver", "estoque.ver"])).toEqual(["estoque.ver"]);
});

test("bloquear expande só o curinga que cobre a chave removida", () => {
  const r = bloquear(["vendas.*", "estoque.ver"], ["vendas.pedidos.editar"], catalogo);
  expect(r.permissoes.sort()).toEqual(["estoque.ver", "vendas.pedidos.ver"]);
  expect(r.perdeTodasLojas).toBe(false);
  // curinga que não cobre nada do que sai continua intacto
  expect(bloquear(["vendas.*", "estoque.ver"], ["estoque.ver"], catalogo).permissoes).toEqual(["vendas.*"]);
});

test("bloquear algo coberto por * desfaz o * e avisa", () => {
  const r = bloquear(["*"], ["estoque.ver"], catalogo);
  expect(r.permissoes).not.toContain("*");
  expect(r.permissoes).toHaveLength(catalogo.length - 1);
  expect(r.perdeTodasLojas).toBe(true);
  expect(inclui(r.permissoes, "estoque.ver")).toBe(false);
  expect(bloquear(["*", "estoque.ver"], ["vendas.pedidos.ver"], catalogo).perdeTodasLojas).toBe(true);
  expect(bloquear(["*"], [], catalogo)).toEqual({ permissoes: ["*"], perdeTodasLojas: false });
});
