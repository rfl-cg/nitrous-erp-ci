import { X } from "@phosphor-icons/react";
import type { Schemas } from "@nitrous/api-client";
import { brl } from "../../lib/format";
import { OCULTO, oculto, type Restricoes } from "../../ui/Protegido";
import { buscarClientesCadastro, RECENTES_CLIENTE } from "../../lib/listas-apoio";
import { BuscaSelect } from "../itens/comum";
import "./rede-credito.css";
import { PessoaSugerida } from "../../ui/Sugestao";

/** CRED-02: escolhe a matriz da rede (limite compartilhado). `nome` é o que aparece enquanto o id ainda não voltou da API. */
export function MatrizCampo({ valor, nome, proprioId, onChange }: { valor?: string; nome?: string; proprioId?: string; onChange: (id: string, nome: string) => void }) {
  if (valor) {
    return (
      <div className="rede-sel" data-testid="matriz-escolhida">
        <span>{nome || "Matriz selecionada"}</span>
        <button type="button" className="icon-btn" aria-label="Remover matriz" onClick={() => onChange("", "")}>
          <X className="ic" />
        </button>
      </div>
    );
  }
  return (
    <BuscaSelect
      label="Matriz (limite compartilhado)"
      placeholder="Digite o nome ou o documento da matriz"
      buscar={(t: string, sinal?: AbortSignal) => buscarClientesCadastro(t, sinal).then((r) => r.filter((p) => p.id !== proprioId))}
      recentes={{ ...RECENTES_CLIENTE, ignorar: proprioId }}
      render={(p, q) => <PessoaSugerida nome={p.nome} documento={p.documento_formatado} q={q} />}
      onPick={(p) => onChange(p.id, p.nome)}
    />
  );
}

/** Aviso «Limite compartilhado com a rede X: usado R$ Y de R$ Z» (vazio quando o cliente não tem rede). */
export function RedeAviso({ rede, restricoes }: { rede?: Schemas["RedeClienteResumo"] | null; restricoes?: Restricoes }) {
  if (!rede) return null;
  const usado = Number(rede.em_uso) + Number(rede.comprometido);
  return (
    <small className="rede-aviso" data-testid="rede-aviso">
      Limite compartilhado com a rede <b>{rede.matriz_nome}</b> ({rede.empresas} cadastros):{" "}
      {oculto({ ...restricoes, campos_ocultos: [] }, "credito") ? <>valores: {OCULTO}</> : <>usado {brl(usado)} {rede.limite ? <>de {brl(rede.limite)}</> : "(sem limite)"}</>}.
      {rede.limite_da_rede && " Este cliente usa o limite da matriz."}
    </small>
  );
}
