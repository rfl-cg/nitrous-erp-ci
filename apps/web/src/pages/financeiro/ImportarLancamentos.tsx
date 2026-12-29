import { ImportarGenerico } from "../cadastros/Importar";
import { brl } from "../../lib/format";
import { dataBRd } from "../estoque/comum";
import { ROTA, TITULO, type Tipo } from "./comum";

/** GAP-03: importar contas a pagar e a receber por planilha, no mesmo assistente de Cadastros e Itens. */
export function ImportarLancamentos({ tipo }: { tipo: Tipo }) {
  const pagar = tipo === "pagar";
  return (
    <div className="fin-importar">
    <ImportarGenerico
      cfg={{
        base: ROTA[tipo],
        rotaImportacao: "/importacoes-financeiro",
        voltar: ROTA[tipo],
        titulo: TITULO[tipo],
        nome: pagar ? "conta a pagar" : "conta a receber",
        plural: pagar ? "contas a pagar" : "contas a receber",
        sub: "Descrição, vencimento, valor e plano de contas; fornecedor, centro de custo, forma e conta são opcionais. Os lançamentos são incluídos em aberto.",
        modeloTexto: "Baixar planilha modelo (2 exemplos)",
        colunas: [
          { label: "Vencimento", render: (l) => <span className="num muted">{l.vencimento ? dataBRd(l.vencimento as string) : "—"}</span> },
          { label: "Valor", render: (l) => <span className="num">{l.valor ? brl(l.valor as string) : "—"}</span> },
          { label: "Plano de contas", render: (l) => <span className="muted">{(l.plano as string) || "—"}</span> },
        ],
        chaves: [[tipo], ["fin-contas"]],
      }}
    />
    </div>
  );
}
