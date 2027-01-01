import { ImportarGenerico } from "../cadastros/Importar";

/** Importação de leads por planilha: mesmo assistente de Cadastros, com a rota de prospecção. */
export function ImportarLeads() {
  return (
    <ImportarGenerico
      cfg={{
        base: "/campo/prospeccoes/leads",
        rotaImportacao: "/importacoes-leads",
        voltar: "/cadastros/prospeccao",
        titulo: "Importar leads",
        nome: "lead",
        plural: "leads",
        sub: "Nome, telefone, e-mail, cidade e mensagem. Cada lead é atribuído à carteira do vendedor da região; contatos repetidos são unificados.",
        colunas: [
          { label: "Telefone", render: (l) => <span className="mono muted">{(l.telefone as string) || "—"}</span> },
          { label: "E-mail", render: (l) => <span className="muted">{(l.email as string) || "—"}</span> },
          { label: "Cidade", render: (l) => <span className="muted">{(l.cidade as string) || "—"}</span> },
        ],
        chaves: [["prospeccao"]],
      }}
    />
  );
}
