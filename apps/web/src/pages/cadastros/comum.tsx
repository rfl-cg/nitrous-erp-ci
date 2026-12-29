import { useNavigate, useRouterState } from "@tanstack/react-router";
import { useTotalDaRota } from "../../lib/listas-apoio";
import { useCan } from "../../lib/session";
import { Tabs } from "../../ui/ui";

export type TipoPessoaRota = "clientes" | "fornecedores" | "transportadoras";

export const PAPEIS: Record<TipoPessoaRota, { papel: "cliente" | "fornecedor" | "transportadora"; nome: string; plural: string; titulo: string; perm: string; artigo: string }> = {
  clientes: { papel: "cliente", nome: "cliente", plural: "clientes", titulo: "Clientes", perm: "cadastros.clientes", artigo: "o" },
  fornecedores: { papel: "fornecedor", nome: "fornecedor", plural: "fornecedores", titulo: "Fornecedores", perm: "cadastros.fornecedores", artigo: "o" },
  transportadoras: { papel: "transportadora", nome: "transportadora", plural: "transportadoras", titulo: "Transportadoras", perm: "cadastros.transportadoras", artigo: "a" },
};

/** Abas do módulo Cadastros (no topo de todas as telas de lista). */
export function CadastrosTabs() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const nav = useNavigate();
  const can = useCan();
  const tc = useTotalDaRota("clientes", "cadastros.clientes.ver");
  const tf = useTotalDaRota("fornecedores", "cadastros.fornecedores.ver");
  const tu = useTotalDaRota("funcionarios", "cadastros.funcionarios.ver");
  const tt = useTotalDaRota("transportadoras", "cadastros.transportadoras.ver");
  const items = [
    { value: "/cadastros/clientes", label: "Clientes", count: tc, perm: "cadastros.clientes.ver" },
    { value: "/cadastros/fornecedores", label: "Fornecedores", count: tf, perm: "cadastros.fornecedores.ver" },
    { value: "/cadastros/funcionarios", label: "Funcionários", count: tu, perm: "cadastros.funcionarios.ver" },
    { value: "/cadastros/transportadoras", label: "Transportadoras", count: tt, perm: "cadastros.transportadoras.ver" },
    { value: "/cadastros/auxiliares", label: "Tipos e campos extras", perm: "cadastros.auxiliares.ver" },
  ].filter((i) => can(i.perm));
  const atual = items.find((i) => path.startsWith(i.value))?.value ?? items[0]?.value;
  return <Tabs className="reveal" items={items} value={atual} onChange={(v) => nav({ to: v })} />;
}

export { UFS_POR_NOME as UFS } from "../../lib/uf";

/** Papéis cujo "Novo" abre em etapas (E-01: cliente; E-02: fornecedor e transportadora). */
export const ROTAS_EM_ETAPAS: TipoPessoaRota[] = ["clientes", "fornecedores", "transportadoras"];
