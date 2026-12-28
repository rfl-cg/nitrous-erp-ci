import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, useCan } from "../../lib/session";
import { Empty, Field, Input, Select, Spinner, useToast } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import "./marketing.css";
import { fmtDataHoraSeg } from "../../lib/datas";

const origens = [
  ["balcao", "No balcão, de viva voz"], ["escrito", "Autorização escrita"], ["campo", "Visita em campo"],
  ["site", "Site"], ["mensagem", "Mensagem"], ["importacao", "Importação com prova"],
  ["link", "Link público"], ["cadastro", "Alteração no cadastro"],
];
const origemLabel = (origem: string) => origens.find(([id]) => id === origem)?.[1] ?? origem;
const ficha = "/clientes/{id}/consentimento-email";

export function Consentimento({ id, emailAlterado }: { id?: string; emailAlterado: boolean }) {
  const pode = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const [ativo, setAtivo] = useState<boolean>();
  const [origem, setOrigem] = useState("");
  const [detalhe, setDetalhe] = useState("");
  const params = { path: { id: id ?? "" } };
  const queryKey = ["consentimento-email", id];
  const leitura = useQuery({ queryKey, enabled: !!id, queryFn: () => api.call(api.client.GET(ficha, { params })) });
  const salvar = useMutation({
    mutationFn: (valor: boolean) => api.call(api.client.PUT(ficha, { params, body: { ativo: valor, origem, detalhe } })),
    onSuccess: (valor) => {
      qc.setQueryData(queryKey, valor);
      setAtivo(undefined);
      setOrigem("");
      setDetalhe("");
      toast("Consentimento registrado.", "ok");
    },
    onError: (erro) => toast(erro.message, "erro"),
  });
  const whatsapp = useMutation({
    mutationFn: () => api.call(api.client.POST("/clientes/{id}/consentimento-email/whatsapp", { params })),
    onError: (erro) => toast(erro.message, "erro"),
  });
  return <fieldset className="mk-panel">
    <legend>Promoções por e-mail <span className="mk-badge">novo</span></legend>
    {!id ? <p>Salve o cliente para registrar o consentimento. O cadastro começa sem autorização.</p> :
      estadoDaLista(leitura, false) === "erro" ? <ErroCarregar q={leitura} oque="o consentimento" /> :
      !leitura.data ? <Spinner label="Carregando consentimento…" /> : <>
        <AvisoAtualizar q={leitura} />
        <label className="mk-check mk-switch"><input type="checkbox" role="switch" checked={ativo ?? leitura.data.ativo}
          disabled={!pode("cadastros.clientes.editar") || emailAlterado || salvar.isPending}
          onChange={(e) => setAtivo(e.target.checked === leitura.data.ativo ? undefined : e.target.checked)} /> Aceita receber promoções por e-mail</label>
        <p>O cliente precisa autorizar expressamente. Não marque em nome dele.</p>
        {emailAlterado && <p>Salve o novo e-mail antes de registrar uma autorização.</p>}
        {leitura.data.ativo && leitura.data.bloqueado && <p role="status">Este e-mail está bloqueado e não recebe promoções.</p>}
        {leitura.data.em && <p>{origemLabel(leitura.data.origem)} · {fmtDataHoraSeg(leitura.data.em)}</p>}
        {ativo !== undefined && !emailAlterado && <div className="mk-fields">
          <Field label={ativo ? "Origem do consentimento" : "Origem da revogação"}><Select value={origem} onChange={(e) => setOrigem(e.target.value)} placeholder="Selecione"
            options={origens.slice(0, 6).map(([value, label]) => ({ value, label }))} /></Field>
          <Field label="Observação"><Input value={detalhe} maxLength={500} onChange={(e) => setDetalhe(e.target.value)} /></Field>
          <button type="button" className="btn" disabled={!origem || salvar.isPending} onClick={() => salvar.mutate(ativo)}>{ativo ? "Registrar consentimento" : "Revogar consentimento"}</button>
        </div>}
        {pode("cadastros.clientes.editar") && !leitura.data.ativo && !emailAlterado && <div className="mk-fields">
          {whatsapp.data ? <a className="btn" href={whatsapp.data.url} target="_blank" rel="noopener noreferrer">Abrir mensagem no WhatsApp</a>
            : <button type="button" className="btn" disabled={whatsapp.isPending} onClick={() => whatsapp.mutate()}>
              Pedir autorização pelo WhatsApp
            </button>}
        </div>}
        <details><summary>Histórico de consentimento</summary>
          {leitura.data.historico?.length ? <ul>{leitura.data.historico.map((evento, i) =>
            <li key={i}>{evento.acao === "concedido" ? "Concedido" : "Revogado"} · {origemLabel(evento.origem)} · {fmtDataHoraSeg(evento.criado_em)}{evento.detalhe && ` · ${evento.detalhe}`}</li>
          )}</ul> : <Empty title="Nenhum registro de consentimento." />}
        </details>
      </>}
  </fieldset>;
}
