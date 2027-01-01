import { ImportarGenerico } from "../cadastros/Importar";

const TEXTOS = {
  orcamento: { base: "/orcamentos", voltar: "/orcamentos", titulo: "Orçamentos", nome: "orçamento", plural: "orçamentos" },
  venda: { base: "/vendas", voltar: "/vendas", titulo: "Vendas", nome: "venda", plural: "vendas" },
} as const;

/** Importar orçamentos e vendas por planilha (V-02b): o mesmo assistente de Cadastros e Itens. Os documentos entram como histórico. */
export function ImportarPedidos({ etapa }: { etapa: "orcamento" | "venda" }) {
  const t = TEXTOS[etapa];
  return (
    <ImportarGenerico
      cfg={{
        ...t,
        rotaImportacao: "/importacoes-pedidos",
        sub: "Uma linha por item; linhas com o mesmo número formam um documento. São importadas como histórico: não baixam estoque nem geram contas a receber.",
        colunas: [
          { label: "Número", render: (l) => <span className="mono muted">{(l.numero as string) || "gerado"}</span> },
          { label: "Data", render: (l) => <span className="muted">{(l.data as string) || "—"}</span> },
          { label: "Item", render: (l) => <span className="muted">{(l.item as string) || "—"}</span> },
        ],
        renumerar: true,
        chaves: [[t.base.slice(1)], ["total"]],
      }}
    />
  );
}
