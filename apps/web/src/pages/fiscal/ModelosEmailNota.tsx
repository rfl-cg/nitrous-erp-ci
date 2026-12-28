import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgCampos } from "../../lib/erro";
import { api, useCan } from "../../lib/session";
import { acaoConflitoDeEdicao } from "../../lib/versao-edicao";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { Field, Input, Spinner, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";

type Modelo = Schemas["ModeloEmailNota"];
const TITULOS: Record<Modelo["modelo"], string> = { nfe: "NF-e e NFC-e", nfse: "NFS-e" };
const CHAVE = ["fiscal-modelos-email"];

function Editor({ m, podeEditar }: { m: Modelo; podeEditar: boolean }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [assunto, setAssunto] = useState(m.assunto);
  const [corpo, setCorpo] = useState(m.corpo);
  const [erros, setErros] = useState<Record<string, string>>({});
  const nome = TITULOS[m.modelo];
  const salvar = async () => {
    setErros({});
    try {
      await api.call(api.client.PUT("/fiscal/modelos-email/{modelo}", { params: { path: { modelo: m.modelo } }, body: { assunto, corpo, versao: m.atualizado_em } }));
      toast(`Texto do e-mail (${nome}) salvo`);
      await qc.invalidateQueries({ queryKey: CHAVE });
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro", acaoConflitoDeEdicao(e));
      } else toast("Não foi possível salvar.", "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar);
  return (
    <div>
      <h4 style={{ margin: "12px 0 8px" }}>
        {nome} {m.padrao && <small className="muted">texto padrão</small>}
      </h4>
      <div className="fgrid">
        <Field label="Assunto" error={erros.assunto}>
          <Input value={assunto} maxLength={200} readOnly={!podeEditar} onChange={(e) => setAssunto(e.target.value)} aria-label={`Assunto do e-mail da ${nome}`} />
        </Field>
        <Field label="Mensagem" error={erros.corpo}>
          <textarea rows={4} style={{ width: "100%" }} maxLength={10000} readOnly={!podeEditar} value={corpo} onChange={(e) => setCorpo(e.target.value)} aria-label={`Mensagem do e-mail da ${nome}`} />
        </Field>
      </div>
      {podeEditar && (
        <button type="button" className="btn" onClick={executar} disabled={ocupado || !assunto.trim() || !corpo.trim()} aria-busy={ocupado}>
          Salvar texto da {nome}
        </button>
      )}
    </div>
  );
}

/** Assunto e mensagem dos e-mails que levam a nota ao cliente (nota-55). */
export function ModelosEmailNota() {
  const can = useCan();
  const q = useQuery({ queryKey: CHAVE, queryFn: () => api.call(api.client.GET("/fiscal/modelos-email", {})) });
  return (
    <section className="fsec" aria-label="Textos de e-mail das notas">
      <header>
        <h2>Textos de e-mail das notas</h2>
        <p>Variáveis: [modelo], [numero], [cliente], [valor], [data], [empresa] e [link]. Sem [link], o link da nota é incluído no final.</p>
      </header>
      {q.isError ? <ErroCarregar q={q} oque="os textos de e-mail" /> : !q.data ? <Spinner /> : (q.data ?? []).map((m) => <Editor key={`${m.modelo}-${m.atualizado_em}`} m={m} podeEditar={can("fiscal.auxiliares.editar")} />)}
    </section>
  );
}
