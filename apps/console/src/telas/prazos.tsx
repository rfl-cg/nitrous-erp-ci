import { useState } from "react";
import { fmtData } from "../../../web/src/lib/datas.ts";
import { get, post, put } from "../api";
import { data } from "../format";
import type { Prazo } from "../tipos";
import { Card, Chip, Estado, Vazio, useCarga, useToast, type Tom } from "../ui";
import { ModalMotivo } from "./motivo";
import { Campo, ModalForm, Texto, useFocoDepois } from "./planos-form";

// Prazos da plataforma: o mesmo cartão serve às chaves (Segurança) e às obrigações (Agenda de obrigações).

const TEXTOS = {
  chave: {
    titulo: "Chaves e validades", sub: "certificados, tokens e senhas de serviço; o segredo não é armazenado", novo: "Registrar chave", editar: "Alterar chave",
    nome: "Nome da chave", local: "Onde é usada", vazio: "Nenhuma chave registrada", vazioTexto: "Registre a validade de cada chave para receber o aviso antes do vencimento.",
  },
  obrigacao: {
    titulo: "Obrigações", sub: "o que precisa ser cumprido em uma data", novo: "Registrar obrigação", editar: "Alterar obrigação",
    nome: "Nome da obrigação", local: "Responsável", vazio: "Nenhuma obrigação registrada", vazioTexto: "Registre a data de cada obrigação para receber o aviso antes do vencimento.",
  },
} as const;

const REPETE = { "": "Não se repete", mensal: "Mensal", trimestral: "Trimestral", anual: "Anual" } as const;
const dataDoDia = (ymd: string) => fmtData(`${ymd}T12:00:00`); // meio-dia: a data pura não volta um dia

function situacaoDe(p: Prazo): { tom: Tom; texto: string } {
  if (p.situacao === "concluido") return { tom: "ok", texto: "Concluída em " + data(p.concluido_em) };
  if (p.situacao === "vencido") return { tom: "bad", texto: "Vencida há " + (p.dias === -1 ? "1 dia" : `${-p.dias} dias`) };
  if (p.dias === 0) return { tom: "warn", texto: "Vence hoje" };
  return { tom: p.situacao === "proximo" ? "warn" : "", texto: "Vence em " + (p.dias === 1 ? "1 dia" : `${p.dias} dias`) };
}

export function CartaoPrazos({ tipo }: { tipo: "chave" | "obrigacao" }) {
  const t = TEXTOS[tipo];
  const c = useCarga(() => get<Prazo[]>(`/plataforma/prazos?tipo=${tipo}`), [tipo]);
  const [editar, setEditar] = useState<Prazo | "novo" | null>(null);
  const [acao, setAcao] = useState<{ p: Prazo; qual: "concluir" | "excluir" } | null>(null);
  const toast = useToast();
  const focar = useFocoDepois();
  const idNovo = `novo-${tipo}`;
  const feito = (msg: string) => { setEditar(null); setAcao(null); toast(msg); c.recarregar(); focar(idNovo); };
  return (
    <Card classe="s12 seg-card" titulo={t.titulo} sub={t.sub} plano acao={<button id={idNovo} className="btn sm primary" onClick={() => setEditar("novo")}>{t.novo}</button>}>
      {tipo === "chave" ? <p className="hint" style={{ padding: "0 16px 10px", margin: 0 }}>O vencimento do servidor é registrado à parte e não aparece nesta lista.</p> : null}
      <Estado c={c} linhas={3}>{(l) => l.length === 0 ? (
        <div style={{ padding: "0 16px 16px" }}><Vazio titulo={t.vazio} texto={t.vazioTexto} /></div>
      ) : (
        <ul className="list" aria-label={t.titulo}>{l.map((p) => {
          const s = situacaoDe(p);
          return (
            <li className="li seg-linha" key={p.id}>
              <div className="mid">
                <b>{p.titulo}</b>
                <span>{[p.local, `Vencimento ${dataDoDia(p.vence_em)}`, REPETE[p.repete], p.observacao].filter(Boolean).join(" · ")}</span>
              </div>
              <Chip tom={s.tom}>{s.texto}</Chip>
              <div className="seg-acoes">
                {p.tipo === "obrigacao" && p.situacao !== "concluido" ? <button className="btn sm" aria-label={`Concluir: ${p.titulo}`} onClick={() => setAcao({ p, qual: "concluir" })}>Concluir</button> : null}
                <button className="btn sm" aria-label={`Alterar: ${p.titulo}`} onClick={() => setEditar(p)}>Alterar</button>
                <button className="btn sm danger" aria-label={`Excluir: ${p.titulo}`} onClick={() => setAcao({ p, qual: "excluir" })}>Excluir</button>
              </div>
            </li>
          );
        })}</ul>
      )}</Estado>
      {editar ? <FormPrazo tipo={tipo} prazo={editar === "novo" ? null : editar} fechar={() => setEditar(null)} feito={() => feito(editar === "novo" ? "Registro salvo." : "Alteração salva.")} /> : null}
      {acao?.qual === "concluir" ? (
        <ModalMotivo id="concluir-prazo" titulo="Concluir obrigação" botao="Concluir obrigação"
          texto={acao.p.repete ? `«${acao.p.titulo}» passa para o próximo vencimento.` : `«${acao.p.titulo}» deixa de gerar avisos.`}
          aoConfirmar={async (motivo) => { await post(`/plataforma/prazos/${acao.p.id}/concluir`, { motivo, vence_em: acao.p.vence_em }); feito("Obrigação concluída."); }} fechar={() => setAcao(null)} />
      ) : null}
      {acao?.qual === "excluir" ? (
        <ModalMotivo id="excluir-prazo" titulo="Excluir registro" botao="Excluir registro" perigo texto={`«${acao.p.titulo}» e os avisos dele serão excluídos.`}
          aoConfirmar={async (motivo) => { await post(`/plataforma/prazos/${acao.p.id}/excluir`, { motivo }); feito("Registro excluído."); }} fechar={() => setAcao(null)} />
      ) : null}
    </Card>
  );
}

function FormPrazo({ tipo, prazo, fechar, feito }: { tipo: "chave" | "obrigacao"; prazo: Prazo | null; fechar: () => void; feito: () => void }) {
  const t = TEXTOS[tipo];
  const [titulo, setTitulo] = useState(prazo?.titulo ?? "");
  const [local, setLocal] = useState(prazo?.local ?? "");
  const [vence, setVence] = useState(prazo?.vence_em ?? "");
  const [repete, setRepete] = useState<string>(prazo?.repete ?? "");
  const [aviso, setAviso] = useState(String(prazo?.aviso_dias ?? 30));
  const [observacao, setObservacao] = useState(prazo?.observacao ?? "");
  return (
    <ModalForm id="form-prazo" titulo={prazo ? t.editar : t.novo} botao="Salvar" fechar={fechar}
      enviar={async (motivo) => {
        const corpo = { tipo, titulo, local, observacao, vence_em: vence, repete, aviso_dias: Number(aviso) || 0, motivo };
        await (prazo ? put(`/plataforma/prazos/${prazo.id}`, corpo) : post("/plataforma/prazos", corpo));
        feito();
      }}>
      {(erros) => (
        <>
          <Texto nome="titulo" rotulo={t.nome} erros={erros} valor={titulo} mudar={setTitulo} maxLength={120} inteiro data-foco />
          <Texto nome="local" rotulo={t.local} erros={erros} valor={local} mudar={setLocal} maxLength={200} inteiro />
          <Texto nome="vence_em" rotulo="Vencimento" erros={erros} valor={vence} mudar={setVence} type="date" />
          <Campo nome="repete" rotulo="Repetição" erros={erros}>
            {(p) => <select className="sel" value={repete} onChange={(e) => setRepete(e.target.value)} {...p}>{Object.entries(REPETE).map(([v, r]) => <option key={v} value={v}>{r}</option>)}</select>}
          </Campo>
          <Texto nome="aviso_dias" rotulo="Avisar com antecedência (dias)" erros={erros} valor={aviso} mudar={(v) => setAviso(v.replace(/\D/g, "").slice(0, 3))} inputMode="numeric" />
          <Texto nome="observacao" rotulo="Observação" erros={erros} valor={observacao} mudar={setObservacao} maxLength={500} inteiro />
        </>
      )}
    </ModalForm>
  );
}
