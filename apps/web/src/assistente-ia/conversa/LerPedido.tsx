// CRM-G07: o rascunho que o «Ler pedido» devolve (foto, PDF, planilha ou áudio). Mesmo padrão dos cartões da conversa (cv-c, cv-l,
// cv-chip): o servidor manda as linhas já casadas com o catálogo; aqui a pessoa confere, escolhe o que ficou em dúvida e só o toque em
// «Adicionar ao pedido» grava (pelo mesmo caminho do pedido vivo). O texto do arquivo aparece como TEXTO, nunca como marcação.
import { Check, Minus, Plus, X } from "@phosphor-icons/react";
import { useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { Spinner } from "../../ui/ui";
import { parseNum } from "../../lib/numeros";

export type LeituraPedido = Schemas["LeituraPedido"];
export type LinhaAplicar = Schemas["AplicarLinha"];

const ORIGEM: Record<string, string> = { foto: "da foto", pdf: "do PDF", planilha: "da planilha", audio: "do áudio" };
const MOTIVO: Record<string, string> = {
  sem_ia: "A leitura de foto e PDF não está ativada neste servidor. Envie uma planilha ou um áudio, ou digite o pedido.",
  teto_ia: "O teto de IA de hoje foi atingido. É renovado à meia-noite. Planilha e comandos simples continuam disponíveis.",
  ia_desligada: "A leitura por IA está desativada no momento. Planilha e comandos simples continuam disponíveis.",
  indisponivel: "Não foi possível ler o arquivo agora. Tente novamente ou digite o pedido.",
};

type Estado = { incluir: boolean; itemId: string; qtd: string };

type Props = { dados: LeituraPedido; fechada: "aplicada" | "descartada" | null; ocupado: boolean; aoAplicar: (linhas: LinhaAplicar[]) => void; aoDescartar: () => void };

export default function LerPedido({ dados, fechada, ocupado, aoAplicar, aoDescartar }: Props) {
  const [est, setEst] = useState<Record<number, Estado>>(() => Object.fromEntries(dados.linhas.map((l) => [l.indice, { incluir: l.situacao === "casou", itemId: l.situacao === "casou" ? l.item_id : "", qtd: l.quantidade }])));
  const muda = (i: number, p: Partial<Estado>) => setEst((e) => ({ ...e, [i]: { ...e[i], ...p } }));
  const escolhidas = dados.linhas.filter((l) => est[l.indice]?.incluir && est[l.indice].itemId && parseNum(est[l.indice].qtd) > 0);
  const aberta = fechada === null;
  const semLinhas = dados.linhas.length === 0;

  return (
    <div className="cv-ler" data-testid="cartao-ler-pedido" data-estado={fechada ?? "aberta"}>
      {dados.transcricao && <div className="fine" data-testid="ler-transcricao">Transcrição: «{dados.transcricao}»</div>}
      {dados.motivo && <div className="alert" role="status" data-testid="ler-motivo">{MOTIVO[dados.motivo] ?? (dados.aviso ? `${dados.aviso} Planilha e comandos simples continuam disponíveis.` : MOTIVO.indisponivel)}</div>}
      {semLinhas && !dados.motivo && <div className="fine">Nenhuma linha de produto encontrada no arquivo.</div>}
      <div className="cv-lin">
        {dados.linhas.map((l) => {
          const e = est[l.indice];
          const q = parseNum(e.qtd);
          const pronta = l.situacao !== "sem_produto";
          return (
            <div className={`cv-l cv-ler-l ${l.situacao}`} key={l.indice} data-testid="ler-linha" data-situacao={l.situacao}>
              <label className="cv-ler-sel">
                <input type="checkbox" checked={e.incluir && !!e.itemId} disabled={!aberta || !pronta || !e.itemId} onChange={(ev) => muda(l.indice, { incluir: ev.target.checked })} aria-label={`Incluir ${l.nome || l.texto}`} />
              </label>
              <div className="n">
                <b>{l.situacao === "casou" ? l.nome : l.texto}</b>
                <small className="num">
                  {l.situacao === "casou" ? `${l.preco} · estoque ${l.estoque}` : l.situacao === "sem_produto" ? "Não encontrado no catálogo" : "Selecione o produto"}
                  {l.situacao === "casou" && l.texto.toLowerCase() !== l.nome.toLowerCase() ? ` · lido: «${l.texto}»` : ""}
                  {l.unidade ? ` · ${l.unidade}` : ""}
                </small>
                {l.aviso && <small className="cv-ler-av">{l.aviso}</small>}
              </div>
              <div className="step" role="group" aria-label={`Quantidade de ${l.texto}`}>
                <button type="button" className="icon-btn" disabled={!aberta || !pronta || q <= 1} onClick={() => muda(l.indice, { qtd: String(Math.max(1, q - 1)) })} aria-label="Diminuir"><Minus className="ic" /></button>
                <span className="num" data-testid="ler-qtd">{e.qtd}</span>
                <button type="button" className="icon-btn" disabled={!aberta || !pronta} onClick={() => muda(l.indice, { qtd: String(q + 1) })} aria-label="Aumentar"><Plus className="ic" /></button>
              </div>
              {l.situacao === "escolher" && (
                <div className="cv-chips cv-ler-ops" role="group" aria-label={`Qual produto é «${l.texto}»?`}>
                  {l.opcoes.map((o) => (
                    <button type="button" className={`cv-chip ${e.itemId === o.id ? "on" : ""}`} key={o.id} aria-pressed={e.itemId === o.id} disabled={!aberta} onClick={() => muda(l.indice, { itemId: o.id, incluir: true })}>{o.rotulo}{o.detalhe && <small>{o.detalhe}</small>}</button>
                  ))}
                </div>
              )}
            </div>
          );
        })}
      </div>
      {dados.ignoradas > 0 && <div className="fine">{dados.ignoradas} {dados.ignoradas === 1 ? "linha do arquivo não incluída" : "linhas do arquivo não incluídas"} (sem produto ou além do limite).</div>}
      {aberta && !semLinhas && (
        <div className="cv-acts">
          <button type="button" className="btn primary" disabled={ocupado || escolhidas.length === 0} data-testid="ler-aplicar"
            onClick={() => aoAplicar(escolhidas.map((l) => ({ item_id: est[l.indice].itemId, quantidade: String(parseNum(est[l.indice].qtd)), unidade: l.unidade })))}>
            {ocupado ? <Spinner label="Adicionando" /> : <Check className="ic" />}Adicionar {escolhidas.length} {escolhidas.length === 1 ? "linha" : "linhas"} ao pedido
          </button>
          <button type="button" className="btn ghost" disabled={ocupado} onClick={aoDescartar} data-testid="ler-descartar"><X className="ic" />Descartar</button>
        </div>
      )}
      {aberta && semLinhas && <div className="cv-acts"><button type="button" className="btn ghost" onClick={aoDescartar}>Fechar</button></div>}
      {fechada === "aplicada" && <span className="tag ok" data-testid="ler-feito">Adicionado ao pedido {ORIGEM[dados.tipo]}</span>}
      {fechada === "descartada" && <span className="tag">Descartado</span>}
      {aberta && !semLinhas && <span className="fine">Nada foi salvo ainda: confira, selecione os itens pendentes de definição e toque em «Adicionar».</span>}
    </div>
  );
}
