import type { ReactNode } from "react";
import { decimalEditavel, numeroPlano, quantidadeEditavel } from "../../lib/numeros";
import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { useImagemProtegida } from "../../lib/imagem";
import { useTotalDaRota } from "../../lib/listas-apoio";
import { api, useCan } from "../../lib/session";
import { Tabs } from "../../ui/ui";
import type { OpcoesAviso } from "../../lib/query-client";
import "./itens.css";

/** Custo, lucro e margem: só com relatorios.custos.ver (Rafael, 16/11/2026). */
export const PERM_VER_CUSTO = "relatorios.custos.ver";
/** Única exceção: o cadastro do item (leitura e gravação) também mostra o custo a quem edita produtos. */
export const PERM_VER_CUSTO_ITEM = "relatorios.custos.ver|itens.produtos.editar";

export type TipoItemRota = "produtos" | "servicos";

export const TIPOS: Record<TipoItemRota, { tipo: "produto" | "servico"; nome: string; plural: string; titulo: string; perm: string }> = {
  produtos: { tipo: "produto", nome: "produto", plural: "produtos", titulo: "Produtos", perm: "itens.produtos" },
  servicos: { tipo: "servico", nome: "serviço", plural: "serviços", titulo: "Serviços", perm: "itens.servicos" },
};

/** Abas do módulo Itens. */
export function ItensTabs() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const nav = useNavigate();
  const can = useCan();
  const tp = useTotalDaRota("produtos", "itens.produtos.ver");
  const ts = useTotalDaRota("servicos", "itens.servicos.ver");
  const items = [
    { value: "/itens/produtos", label: "Produtos", count: tp, perm: "itens.produtos.ver" },
    { value: "/itens/servicos", label: "Serviços", count: ts, perm: "itens.servicos.ver" },
    { value: "/itens/etiquetas", label: "Etiquetas", perm: "itens.produtos.ver" },
    { value: "/itens/precos-concorrentes", label: "Preços dos concorrentes", perm: "precos.concorrentes.ver" },
    { value: "/itens/auxiliares", label: "Grupos, unidades e grades", perm: "itens.auxiliares.ver" },
  ].filter((i) => can(i.perm));
  const atual = items.find((i) => path.startsWith(i.value))?.value ?? items[0]?.value;
  return <Tabs className="reveal" items={items} value={atual} onChange={(v) => nav({ to: v })} />;
}

// ---------- dados auxiliares (cache longo: mudam pouco) ----------
export const useUnidades = () => useQuery({ queryKey: ["unidades"], queryFn: () => api.call(api.client.GET("/unidades")), staleTime: 60_000 });
export const useGrupos = (opcoes?: OpcoesAviso) => useQuery({ ...opcoes, queryKey: ["grupos-produtos"], queryFn: () => api.call(api.client.GET("/grupos-produtos")), staleTime: 60_000 });
export const useTabelas = (opcoes?: OpcoesAviso) => useQuery({ ...opcoes, queryKey: ["tabelas-preco"], queryFn: () => api.call(api.client.GET("/tabelas-preco")), staleTime: 60_000 });
export const useGrades = () => useQuery({ queryKey: ["grades"], queryFn: () => api.call(api.client.GET("/grades")), staleTime: 60_000 });
export const useExtras = (entidade: "produto" | "servico", opcoes?: OpcoesAviso) =>
  useQuery({ ...opcoes, queryKey: ["campos-extras", entidade], queryFn: () => api.call(api.client.GET("/campos-extras", { params: { query: { entidade } } })), staleTime: 60_000 });

export const nomeGrupo = (g: Schemas["GrupoProduto"]) => (g.pai_nome ? `${g.pai_nome} › ${g.nome}` : g.nome);

/** Classe de cor do estoque na lista (a regra é a mesma do celular, em lib/estoque-cor). */
export { classeEstoque } from "../../lib/estoque-cor";

/** Baixa uma imagem protegida (anexo) e devolve uma URL local (DUP-34: o miolo mora em `lib/imagem`). */
export function useImagem(id?: string | null) {
  return useImagemProtegida(id ? `/anexos/${id}` : null).url;
}

/** O campo de busca com lista suspensa é o mesmo em todo o sistema (BUSCA-02): mora em `ui/BuscaCampo`; o nome antigo segue valendo. */
export { BuscaCampo as BuscaSelect } from "../../ui/BuscaCampo";

export const ORIGENS = [
  "0 — Nacional, exceto as dos códigos 3, 4, 5 e 8",
  "1 — Estrangeira, importação direta",
  "2 — Estrangeira, adquirida no mercado interno",
  "3 — Nacional, conteúdo de importação acima de 40% e até 70%",
  "4 — Nacional, produzida conforme processos produtivos básicos",
  "5 — Nacional, conteúdo de importação de até 40%",
  "6 — Estrangeira, importação direta, sem similar nacional (CAMEX)",
  "7 — Estrangeira, mercado interno, sem similar nacional (CAMEX)",
  "8 — Nacional, conteúdo de importação acima de 70%",
];

export const unitario = (v: string | number | undefined | null, casas = 2) =>
  typeof v === "number" ? numeroPlano(v, casas) : decimalEditavel(v, casas);
export { quantidadeEditavel };

const SEM_CAIXA = { display: "contents" } as const;

/** Moldura que não troca a posição do conteúdo: no computador as caixas não existem para o layout; no celular são a tela.
 *  Assim o formulário aberto e o que foi digitado sobrevivem ao aparelho girado. */
export function MolduraItens({ celular, cabeca, children }: { celular: boolean; cabeca: ReactNode; children: ReactNode }) {
  return (
    <div className={celular ? "it-cel pr-cel" : undefined} style={celular ? undefined : SEM_CAIXA}>
      <div className={celular ? "cel cel-tela" : undefined} style={celular ? undefined : SEM_CAIXA}>
        {celular && cabeca}
        <div className={celular ? "cel-corpo" : undefined} style={celular ? undefined : SEM_CAIXA}>
          {children}
        </div>
      </div>
    </div>
  );
}
