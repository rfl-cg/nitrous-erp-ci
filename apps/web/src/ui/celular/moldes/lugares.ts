// Os lugares da barra de baixo por função, para as cenas da conferência.
import { ArrowCircleDown, ArrowCircleUp, Barcode, CalendarCheck, ClipboardText, House, List, ListChecks, Package, Plus, Receipt, ShoppingCartSimple, Truck, Users, Wallet } from "@phosphor-icons/react";
import type { Lugar } from "../Barra";

export type Funcao = "dono" | "vendedor" | "financeiro" | "estoque" | "entregador";

export function lugares(funcao: Funcao, ir: (cena: string) => void): Lugar[] {
  const l = (id: string, rotulo: string, icone: Lugar["icone"], cena: string, extra?: Partial<Lugar>): Lugar => ({ id, rotulo, icone, aoTocar: () => ir(cena), ...extra });
  const menu = l("menu", "Menu", List, "barras", { peso: "regular" });
  const mapa: Record<Funcao, Lugar[]> = {
    dono: [l("inicio", "Início", House, "barras", { ativo: true }), l("vendas", "Vendas", Receipt, "lista"), l("novo", "Novo", Plus, "folhas", { destaque: true, peso: "bold" }), l("fin", "Financeiro", Wallet, "lista"), menu],
    vendedor: [l("hoje", "Hoje", CalendarCheck, "barras", { ativo: true }), l("clientes", "Clientes", Users, "lista"), l("vender", "Vender", ShoppingCartSimple, "passos", { destaque: true, selo: 3 }), l("pedidos", "Pedidos", ClipboardText, "lista"), menu],
    financeiro: [l("inicio", "Início", House, "barras", { ativo: true }), l("pagar", "A pagar", ArrowCircleUp, "lista"), l("nova", "Nova conta", Plus, "formulario", { destaque: true, peso: "bold" }), l("receber", "A receber", ArrowCircleDown, "lista"), menu],
    estoque: [l("inicio", "Início", House, "barras", { ativo: true }), l("produtos", "Produtos", Package, "lista"), l("ler", "Ler código", Barcode, "leitor", { destaque: true, peso: "bold" }), l("contagens", "Contagens", ListChecks, "lista"), menu],
    entregador: [l("hoje", "Hoje", CalendarCheck, "barras", { ativo: true }), l("entregas", "Entregas", Truck, "lista"), l("ler", "Ler código", Barcode, "leitor", { destaque: true, peso: "bold" }), l("clientes", "Clientes", Users, "lista"), menu],
  };
  return mapa[funcao];
}
