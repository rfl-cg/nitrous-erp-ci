import { Copy } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { fmtDiaISO } from "../lib/datas";
import { msgErro } from "../lib/erro";
import { linkWeb } from "../lib/links";
import { api } from "../lib/session";
import { lerSuporte } from "../lib/suporte";
import { useConfirm, useToast } from "./ui";
import { useCopiar } from "./useCopiar";

export type TipoLink = "orcamento" | "venda" | "nfe" | "nfce" | "nfse" | "cotacao_fornecedor" | "pacote_contador" | "campanha";

// LINK-01: o caminho do documento na API (sem o «/link»).
const CAMINHO: Record<TipoLink, (id: string, fornecedor?: string) => string> = {
  orcamento: (id) => `/orcamentos/${id}`,
  venda: (id) => `/vendas/${id}`,
  nfe: (id) => `/fiscal/nfe/${id}`,
  nfce: (id) => `/fiscal/nfce/${id}`,
  nfse: (id) => `/fiscal/nfse/${id}`,
  cotacao_fornecedor: (id, f) => `/cotacoes/${id}/fornecedores/${f}`,
  pacote_contador: (id) => `/fiscal/pacote-contador/${id}`,
  campanha: (id) => `/marketing/campanhas/${id}`,
};

type Props = {
  tipo: TipoLink;
  id: string;
  fornecedorId?: string;
  /** Quem pode enviar o link pode cancelar e gerar. */
  pode: boolean;
  /** Mostra o endereço gerado, com botão de copiar (onde a tela não o mostra em outro lugar). */
  mostrarLink?: boolean;
  /** Depois de cancelar ou gerar: recarregar o documento na tela. */
  aoMudar?: () => void;
};

/** «Vale até», «Cancelar link» e «Gerar novo link» do link público de um documento. No acesso de suporte não aparece: o link é segredo da empresa. */
export function LinkPublico(props: Props) {
  return lerSuporte() ? null : <Validade {...props} />;
}

function Validade({ tipo, id, fornecedorId, pode, mostrarLink, aoMudar }: Props) {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [copiar] = useCopiar();
  const [ocupado, setOcupado] = useState(false);
  const chave = ["link-publico", tipo, id, fornecedorId ?? ""];
  // o caminho muda conforme o documento; o tipo da resposta é o mesmo em todos
  const rota = `${CAMINHO[tipo](id, fornecedorId)}/link` as "/vendas/{id}/link";
  const q = useQuery({ queryKey: chave, queryFn: () => api.call(api.client.GET(rota, { params: { path: { id } } })) });
  const s = q.data;
  const semGerar = tipo === "campanha";

  const agir = async (acao: "cancelar" | "gerar") => {
    const ok =
      acao === "cancelar"
        ? await confirm("Cancelar o link?", semGerar ? "As imagens e o «ver no navegador» já enviados deixam de abrir imediatamente." : "O endereço deixa de funcionar imediatamente. O documento não é alterado.", "Cancelar link", true, "Voltar")
        : s?.situacao !== "ativo" || (await confirm("Gerar um link novo?", "O link atual deixa de abrir imediatamente. Envie o novo aos destinatários.", "Gerar novo link"));
    if (!ok) return;
    setOcupado(true);
    try {
      const params = { params: { path: { id } } };
      qc.setQueryData(chave, await (acao === "cancelar" ? api.call(api.client.DELETE(rota, params)) : api.call(api.client.POST(rota, params))));
      toast(acao === "cancelar" ? "Link cancelado" : "Link novo gerado");
      aoMudar?.();
    } catch (e) {
      toast(msgErro(e), "erro");
    } finally {
      setOcupado(false);
    }
  };

  if (q.isError)
    return (
      <div className="link-validade">
        <small className="muted">Não foi possível ver a validade do link.</small>
        <button type="button" className="btn ghost" onClick={() => void q.refetch()}>
          Tentar novamente
        </button>
      </div>
    );
  if (!s) return null;
  const ate = s.vale_ate ? fmtDiaISO(s.vale_ate) : "";
  const texto =
    s.situacao === "cancelado" ? "Link cancelado" : s.situacao === "vencido" ? `Link vencido em ${ate}` : s.situacao === "sem_link" ? "Ainda sem link" : ate ? `Válida até ${ate}` : "Link ativo";
  return (
    <div className="link-validade" data-testid="link-validade" data-situacao={s.situacao}>
      <small className={s.situacao === "ativo" ? "muted" : "link-fora"}>{texto}</small>
      {mostrarLink && s.link && s.situacao === "ativo" && (
        <span className="link-endereco">
          <a href={linkWeb(s.link)} target="_blank" rel="noopener noreferrer">
            {s.link.replace(/^https?:\/\//, "")}
          </a>
          <button type="button" className="icon-btn" onClick={() => void copiar(s.link, { ok: "Link copiado" })} aria-label="Copiar link">
            <Copy className="ic" />
          </button>
        </span>
      )}
      {pode && (
        <span className="link-acoes">
          {s.situacao === "ativo" && (
            <button type="button" className="btn ghost" disabled={ocupado} onClick={() => void agir("cancelar")}>
              Cancelar link
            </button>
          )}
          {!semGerar && (
            <button type="button" className="btn ghost" disabled={ocupado} onClick={() => void agir("gerar")}>
              {s.situacao === "sem_link" ? "Gerar link" : "Gerar novo link"}
            </button>
          )}
        </span>
      )}
      {node}
    </div>
  );
}
