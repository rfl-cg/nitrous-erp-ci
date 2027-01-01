import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../lib/erro";
import { brl } from "../lib/format";
import { paraCentavos } from "../lib/numeros";
import { api } from "../lib/session";
import { Field, Input, Modal, useToast } from "./ui";

// Q11: aprovação em lote dos pedidos de alçada que o servidor marcou «em_lote» (valor por item abaixo do definido pela empresa).
// Confirmação reforçada: nada vem marcado, a lista mostra o total e a pessoa digita a frase. O servidor confere tudo de novo e
// decide cada pedido sozinho.

// o servidor aceita até 50 por lote
const MAXIMO = 50;

export type ItemLote = { id: string; valor: string; titulo: string; detalhe: string };

export function AprovacaoLote({ itens, aberto, aoFechar }: { itens: ItemLote[]; aberto: boolean; aoFechar: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [marcados, setMarcados] = useState<string[]>([]);
  const [frase, setFrase] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [erro, setErro] = useState("");
  const [recusados, setRecusados] = useState<string[]>([]);

  const escolhidos = itens.filter((i) => marcados.includes(i.id));
  const total = escolhidos.reduce((s, i) => s + paraCentavos(Number(i.valor)), 0) / 100;
  const esperado = `APROVAR ${escolhidos.length}`;

  const fechar = () => {
    setMarcados([]);
    setFrase("");
    setErro("");
    setRecusados([]);
    aoFechar();
  };
  const aprovar = async () => {
    setEnviando(true);
    setErro("");
    setRecusados([]);
    try {
      const r = await api.call(api.client.POST("/aprovacoes/lote", { body: { ids: escolhidos.map((i) => i.id), total: total.toFixed(2), confirmacao: esperado } }));
      const falhas = (r.itens ?? []).filter((i) => i.erro).map((i) => `${escolhidos.find((e) => e.id === i.id)?.titulo ?? "Pedido"}: ${i.erro}`);
      await Promise.all(["aprovacao", "mcp-aprovacoes", "notificacoes"].map((k) => qc.invalidateQueries({ queryKey: [k] })));
      if (falhas.length) {
        setRecusados(falhas);
        setMarcados([]);
        setFrase("");
      } else {
        toast(r.aprovadas === escolhidos.length ? `${r.aprovadas} pedido(s) aprovado(s).` : "Votos registrados; alguns pedidos ainda exigem outra pessoa.");
        fechar();
      }
    } catch (e) {
      setErro(msgErro(e, "Não foi possível aprovar o lote."));
    } finally {
      setEnviando(false);
    }
  };

  return (
    <Modal
      open={aberto}
      onClose={fechar}
      title="Aprovar em lote"
      footer={
        <>
          <button className="btn ghost" onClick={fechar}>
            Voltar
          </button>
          <button className="btn primary" onClick={aprovar} disabled={enviando || escolhidos.length === 0 || frase !== esperado} data-testid="am-lote-confirmar">
            Aprovar {escolhidos.length} pedido(s)
          </button>
        </>
      }
    >
      <p className="am-modal-p">
        Marque os pedidos conferidos. Cada pedido é aprovado e registrado individualmente.{itens.length > MAXIMO && ` Máximo de ${MAXIMO} por vez.`}
      </p>
      <ul className="am-lote-lista">
        {itens.map((i) => (
          <li key={i.id}>
            <label className="am-lote-item" data-testid="am-lote-item">
              <input type="checkbox" checked={marcados.includes(i.id)} disabled={marcados.length >= MAXIMO && !marcados.includes(i.id)} onChange={(e) => setMarcados(e.target.checked ? [...marcados, i.id] : marcados.filter((x) => x !== i.id))} />
              <span>
                <b>{i.titulo}</b>
                <small className="muted">{i.detalhe}</small>
              </span>
            </label>
          </li>
        ))}
      </ul>
      <p className="am-lote-total" data-testid="am-lote-total">
        Total: <b>{brl(total)}</b> em {escolhidos.length} pedido(s)
      </p>
      {escolhidos.length > 0 && (
        <Field label={`Digite ${esperado} para confirmar`}>
          <Input value={frase} onChange={(e) => setFrase(e.target.value.toUpperCase())} autoComplete="off" data-testid="am-lote-frase" />
        </Field>
      )}
      {recusados.length > 0 && (
        <div className="am-erro" role="alert">
          {recusados.map((r) => (
            <div key={r}>{r}</div>
          ))}
        </div>
      )}
      {erro && <div className="am-erro" role="alert">{erro}</div>}
    </Modal>
  );
}
