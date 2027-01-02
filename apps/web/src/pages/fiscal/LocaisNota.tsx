import { msgErroLocal } from "../../lib/erro";
import { useState } from "react";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { CidadeInput } from "../../ui/CidadeInput";
import { api } from "../../lib/session";
import { Field, Input, Select, Switch, useToast } from "../../ui/ui";
import { type LocalNota } from "./comum";
import { UFS } from "../../lib/uf";
import { useParteAuto } from "../../lib/useParteAuto";
import { CnpjStatus } from "../../ui/CnpjStatus";
import type { Schemas } from "@nitrous/api-client";

/** Local de retirada ou de entrega da NF-e com CPF/CNPJ e IE próprios (X-39, NT 2026.007). */
export const localVazio = (): LocalNota => ({ documento: "", nome: "", ie: "", email: "", cep: "", logradouro: "", numero: "", complemento: "", bairro: "", cidade: "", codigo_municipio: "", uf: "", telefone: "" });

type Tipo = "retirada" | "entrega";
export type ConsultaLocal = ReturnType<typeof useParteAuto<LocalNota>>;
type Diagnostico = { tipo: Tipo; situacao: string; mensagens: string[]; simulado: boolean };

const TEXTOS: Record<Tipo, { titulo: string; ajuda: string; rotulo: string }> = {
  retirada: { titulo: "Local de retirada", ajuda: "Apenas quando a mercadoria sai de um endereço diferente do da loja.", rotulo: "Informar local de retirada" },
  entrega: { titulo: "Local de entrega", ajuda: "Apenas quando a entrega ocorre em um endereço diferente do destinatário.", rotulo: "Informar local de entrega" },
};

// UX-22d: os erros destes campos vêm da gravação do NotaForm, cujo `useIrParaErro` já leva ao primeiro (`.has-error`)
// CNPJ e CEP se consultam sozinhos (CNPJ-62). O `auto` mora no formulário, acima das duas vistas, para a troca de vista não
// esquecer o que a consulta preencheu; xNome e e-mail do local têm 60 caracteres.
function LocalCampos({ tipo, valor, onChange, erro, auto }: { tipo: Tipo; valor: LocalNota; onChange: (v: LocalNota) => void; erro: (k: string) => string | undefined; auto: ConsultaLocal }) {
  const set = (k: keyof LocalNota, v: string) => onChange({ ...valor, [k]: v });
  const nome = TEXTOS[tipo].titulo.toLowerCase();
  return (
    <div className="fgrid g4" style={{ marginTop: 12 }}>
      <Field como="div" label="CPF ou CNPJ" req error={erro(`${tipo}.documento`)}>
        <Input kind="cpfcnpj" value={valor.documento} onChange={(ev) => (set("documento", ev.target.value), auto.digitarDocumento(ev.target.value))} aria-label={`CPF ou CNPJ do ${nome}`} />
        <CnpjStatus estado={auto.estado} onBuscarDeNovo={auto.buscarDeNovo} />
      </Field>
      <Field label="Razão social ou nome" span={2}>
        <Input value={valor.nome ?? ""} maxLength={60} onChange={(ev) => set("nome", ev.target.value)} aria-label={`Nome do ${nome}`} />
      </Field>
      <Field label="Inscrição estadual" hint="Vazio = não informa" error={erro(`${tipo}.ie`)}>
        <Input value={valor.ie ?? ""} onChange={(ev) => set("ie", ev.target.value)} aria-label={`Inscrição estadual do ${nome}`} />
      </Field>
      <Field label="CEP">
        <Input kind="cep" value={valor.cep ?? ""} onChange={(ev) => (set("cep", ev.target.value), auto.digitarCEP(ev.target.value))} aria-label={`CEP do ${nome}`} />
      </Field>
      <Field label="Logradouro" span={2} req error={erro(`${tipo}.logradouro`)}>
        <Input value={valor.logradouro ?? ""} onChange={(ev) => set("logradouro", ev.target.value)} aria-label={`Logradouro do ${nome}`} />
      </Field>
      <Field label="Número" req error={erro(`${tipo}.numero`)}>
        <Input value={valor.numero ?? ""} onChange={(ev) => set("numero", ev.target.value)} aria-label={`Número do ${nome}`} />
      </Field>
      <Field label="Complemento">
        <Input value={valor.complemento ?? ""} onChange={(ev) => set("complemento", ev.target.value)} aria-label={`Complemento do ${nome}`} />
      </Field>
      <Field label="Bairro" req error={erro(`${tipo}.bairro`)}>
        <Input value={valor.bairro ?? ""} onChange={(ev) => set("bairro", ev.target.value)} aria-label={`Bairro do ${nome}`} />
      </Field>
      <Field label="Cidade">
        <CidadeInput value={valor.cidade ?? ""} uf={valor.uf} aria-label={`Cidade do ${nome}`} aoTexto={(v) => onChange({ ...valor, cidade: v, codigo_municipio: "" })} aoEscolher={(m) => onChange({ ...valor, cidade: m.nome, uf: m.uf, codigo_municipio: m.codigo })} />
      </Field>
      <Field label="Código IBGE do município" hint="7 números" error={erro(`${tipo}.codigo_municipio`)}>
        <Input value={valor.codigo_municipio ?? ""} onChange={(ev) => set("codigo_municipio", ev.target.value)} aria-label={`Código IBGE do município do ${nome}`} />
      </Field>
      <Field label="Estado" req error={erro(`${tipo}.uf`)}>
        <Select value={valor.uf ?? ""} onChange={(ev) => set("uf", ev.target.value)} placeholder="UF" options={UFS.map((u) => ({ value: u, label: u }))} aria-label={`Estado do ${nome}`} />
      </Field>
      <Field label="Telefone">
        <Input kind="telefone" value={valor.telefone ?? ""} onChange={(ev) => set("telefone", ev.target.value)} aria-label={`Telefone do ${nome}`} />
      </Field>
      <Field label="E-mail" span={2}>
        <Input kind="email" value={valor.email ?? ""} maxLength={60} onChange={(ev) => set("email", ev.target.value)} aria-label={`E-mail do ${nome}`} />
      </Field>
    </div>
  );
}

/**
 * Seção «Retirada e entrega» da NF-e. Sem os interruptores ligados nada muda na nota. Com a nota já salva, «Conferir cadastro (CCC)»
 * consulta a SEFAZ da UF do local e diz o que corrigir antes de emitir.
 */
export function LocaisNota({ retirada, entrega, onRetirada, onEntrega, auto, erro, notaId, salva }: {
  auto: Record<Tipo, ConsultaLocal>;
  retirada: LocalNota | null;
  entrega: LocalNota | null;
  onRetirada: (v: LocalNota | null) => void;
  onEntrega: (v: LocalNota | null) => void;
  erro: (k: string) => string | undefined;
  notaId?: string;
  /** A nota gravada tem os mesmos locais que a tela mostra (a conferência usa o que está salvo). */
  salva: boolean;
}) {
  const toast = useToast();
  const [diag, setDiag] = useState<Diagnostico[] | null>(null);
  const [consultando, setConsultando] = useState(false);
  // o diagnóstico é do que estava na tela: sai quando o local muda, também pelo preenchimento automático
  useReiniciarAoTrocar([retirada, entrega], () => setDiag(null));

  const conferir = async () => {
    if (!notaId) return;
    setConsultando(true);
    try {
      const r = (await api.call(api.client.POST("/fiscal/nfe/{id}/diagnostico-locais", { params: { path: { id: notaId } } }))) as { locais: Diagnostico[] };
      setDiag(r.locais);
    } catch (err) {
      toast(msgErroLocal(err, "Não foi possível conferir o cadastro agora."), "erro");
    } finally {
      setConsultando(false);
    }
  };

  const bloco = (tipo: Tipo, valor: LocalNota | null, onChange: (v: LocalNota | null) => void) => (
    <div key={tipo}>
      <div className="cfg-row">
        <div>
          <b>{TEXTOS[tipo].titulo}</b>
          <small>{TEXTOS[tipo].ajuda}</small>
        </div>
        <Switch checked={!!valor} onChange={(v) => (setDiag(null), onChange(v ? localVazio() : null))} label={TEXTOS[tipo].rotulo} />
      </div>
      {valor && <LocalCampos tipo={tipo} valor={valor} onChange={(v) => (setDiag(null), onChange(v))} erro={erro} auto={auto[tipo]} />}
      {diag
        ?.filter((d) => d.tipo === tipo)
        .map((d) => (
          <div key={d.tipo} className={d.situacao === "ok" ? "note" : "note warn"} style={{ marginTop: 8 }} role="status">
            {d.mensagens.map((m, i) => (
              <p key={i} style={{ margin: 0 }}>
                {m}
              </p>
            ))}
            {d.simulado && <small>Resposta simulada: o emissor está em modo de teste.</small>}
          </div>
        ))}
    </div>
  );

  return (
    <section className="fsec reveal" aria-label="Retirada e entrega">
      <header>
        <h2>Retirada e entrega</h2>
        <p>Locais com CPF/CNPJ e inscrição estadual próprios (NT 2026.007). Deixe desativado para emitir normalmente.</p>
      </header>
      {bloco("retirada", retirada, onRetirada)}
      {bloco("entrega", entrega, onEntrega)}
      {notaId && (retirada || entrega) && (
        <div style={{ marginTop: 12 }}>
          <button type="button" className="btn" onClick={conferir} disabled={consultando || !salva} aria-busy={consultando}>
            {consultando ? "Consultando…" : "Conferir cadastro (CCC)"}
          </button>
          {!salva && <small style={{ marginLeft: 8 }}>Salve a nota para conferir.</small>}
        </div>
      )}
    </section>
  );
}

export type Exportacao = Schemas["NotaExportacao"];

/**
 * «Informar local de embarque» (grupo exporta da NF-e). Só aparece na saída com destino no exterior e com o recurso ligado pela
 * empresa (ou quando o rascunho já tem os dados, para poder tirá-los).
 */
export function LocalEmbarque({ valor, onChange, erro }: { valor: Exportacao | null; onChange: (v: Exportacao | null) => void; erro: (k: string) => string | undefined }) {
  const set = (k: keyof Exportacao, v: string) => valor && onChange({ ...valor, [k]: v });
  return (
    <section className="fsec reveal" aria-label="Exportação">
      <header>
        <h2>Exportação</h2>
        <p>O Nitrous ainda não emite operações com o exterior: estes dados ficam salvos no rascunho.</p>
      </header>
      <div className="cfg-row">
        <div>
          <b>Local de embarque</b>
          <small>Ponto de saída da mercadoria do País.</small>
          {erro("exportacao") && <p className="err">{erro("exportacao")}</p>}
        </div>
        <Switch checked={!!valor} onChange={(v) => onChange(v ? { uf_saida: "", local_embarque: "", local_despacho: "" } : null)} label="Informar local de embarque" />
      </div>
      {valor && (
        <div className="fgrid g4" style={{ marginTop: 12 }}>
          <Field label="Estado de embarque" req error={erro("exportacao.uf_saida")}>
            <Select value={valor.uf_saida} onChange={(ev) => set("uf_saida", ev.target.value)} placeholder="UF" options={UFS.map((u) => ({ value: u, label: u }))} aria-label="Estado de embarque" />
          </Field>
          <Field label="Local de embarque" req error={erro("exportacao.local_embarque")}>
            <Input value={valor.local_embarque} maxLength={60} onChange={(ev) => set("local_embarque", ev.target.value)} aria-label="Local de embarque" />
          </Field>
          <Field label="Local de despacho" span={2} hint="Recinto alfandegado, se houver" error={erro("exportacao.local_despacho")}>
            <Input value={valor.local_despacho ?? ""} maxLength={60} onChange={(ev) => set("local_despacho", ev.target.value)} aria-label="Local de despacho" />
          </Field>
        </div>
      )}
    </section>
  );
}
