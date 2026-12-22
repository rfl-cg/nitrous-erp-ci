import { FileArrowDown, ShieldCheck } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../../lib/erro";
import { dataBR, dataHoraBR, salvarArquivo } from "../../lib/format";
import { api } from "../../lib/session";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { Field, Modal, useToast } from "../../ui/ui";
import type { TipoPessoaRota } from "./comum";
import "./privacidade.css";

const resultadoLabel: Record<string, string> = { relatorio_gerado: "Relatório entregue", anonimizado: "Anonimizado",
  anonimizado_parcial: "Anonimizado em parte (guarda fiscal)", recusado_bloqueado: "Não anonimizado (marketing bloqueado)" };

/** CAD-02: direitos do titular (LGPD) na ficha: relatório de dados e anonimização, com o histórico dos pedidos e o prazo de 15 dias. */
export function Privacidade({ rota, id, codigo, anonimizadoEm, completaEm }: { rota: TipoPessoaRota; id: string; codigo: number; anonimizadoEm?: string; completaEm?: string }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [solicitante, setSolicitante] = useState("");
  const [data, setData] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const [anon, setAnon] = useState(false);
  const [conf, setConf] = useState("");
  const [recusa, setRecusa] = useState<string[] | null>(null);
  const lista = useQuery({ queryKey: [rota, "privacidade", id], queryFn: () => api.call(api.client.GET("/privacidade/solicitacoes", { params: { query: { pessoa_id: id } } })) });
  const entrada = { solicitante, solicitada_em: data || undefined };

  const relatorio = async (formato: "pdf" | "json") => {
    setOcupado(true);
    try {
      const { blob } = await api.callBlob(api.client.POST(`/${rota}/{id}/privacidade/relatorio` as "/clientes/{id}/privacidade/relatorio", { params: { path: { id } }, body: { ...entrada, formato }, parseAs: "blob" }));
      salvarArquivo(blob, `dados-titular-${codigo}.${formato}`);
      qc.invalidateQueries({ queryKey: [rota, "privacidade", id] });
    } catch (e) {
      toast(msgErro(e, "Não foi possível gerar o relatório."), "erro");
    } finally {
      setOcupado(false);
    }
  };

  const anonimizar = async () => {
    setOcupado(true);
    try {
      const r = await api.call(api.client.POST(`/${rota}/{id}/privacidade/anonimizar` as "/clientes/{id}/privacidade/anonimizar", { params: { path: { id } }, body: { ...entrada, confirmacao: conf } }));
      qc.invalidateQueries({ queryKey: [rota] });
      setAnon(false);
      setConf("");
      if (r.resultado === "anonimizado") toast("Cadastro anonimizado");
      else if (r.resultado === "anonimizado_parcial") toast(`Anonimizado em parte: nome e documento ficam até ${dataBR(r.completa_em ?? "")} (guarda fiscal)`);
      else setRecusa(r.motivos ?? []);
    } catch (e) {
      toast(msgErro(e, "Não foi possível anonimizar."), "erro");
    } finally {
      setOcupado(false);
    }
  };

  return (
    <div className="priv" data-testid="privacidade">
      {anonimizadoEm && (
        <p className="priv-aviso" role="status">
          <ShieldCheck className="ic" /> {completaEm
            ? `Cadastro anonimizado em parte em ${dataHoraBR(anonimizadoEm)}: contatos, endereço, foto, anotações e mensagens saíram; nome e documento ficam por causa da guarda fiscal de 5 anos. A anonimização completa é possível a partir de ${dataBR(completaEm)}.`
            : `Cadastro anonimizado em ${dataHoraBR(anonimizadoEm)}. Nome, documento, contatos e endereço viraram marcadores; notas e valores continuam guardados.`}
        </p>
      )}
      <section className="priv-bloco">
        <h3>Pedido do titular</h3>
        <p className="muted small">A Lei Geral de Proteção de Dados dá à pessoa 15 dias para receber a resposta, contados do dia em que ela pediu.</p>
        <div className="priv-campos">
          <Field label="Como pediu" hint="Ex.: por e-mail, no balcão. Não escreva dados pessoais.">
            <input value={solicitante} maxLength={200} onChange={(e) => setSolicitante(e.target.value)} data-testid="priv-solicitante" />
          </Field>
          <Field label="Dia do pedido" hint="Em branco = hoje">
            <input type="date" value={data} onChange={(e) => setData(e.target.value)} />
          </Field>
        </div>
      </section>
      <section className="priv-bloco">
        <h3>Relatório de dados</h3>
        <p className="muted small">Tudo o que a empresa guarda sobre {rota === "clientes" ? "o cliente" : "o cadastro"}: ficha, contatos, pedidos, financeiro, notas, mensagens e consentimentos.</p>
        <div className="priv-acoes">
          <button className="btn" disabled={ocupado} onClick={() => relatorio("pdf")} data-testid="priv-pdf">
            <FileArrowDown className="ic" /> Baixar PDF
          </button>
          <button className="btn ghost" disabled={ocupado} onClick={() => relatorio("json")} data-testid="priv-json">
            <FileArrowDown className="ic" /> Baixar JSON
          </button>
        </div>
      </section>
      {(!anonimizadoEm || !!completaEm) && (
        <section className="priv-bloco perigo">
          <h3>Anonimizar</h3>
          <p className="muted small">
            Troca nome, documento, contatos e endereço por marcadores. Valores e notas fiscais ficam (guarda legal de 5 anos). Nota fiscal dentro da guarda de 5 anos: só nome e documento ficam, até a data em que dá para anonimizar de vez. Conta em aberto: não anonimiza, só deixa de receber promoções. Não tem desfazer.
          </p>
          <div className="priv-acoes">
            <button className="btn danger" onClick={() => setAnon(true)} data-testid="priv-anonimizar">
              Anonimizar cadastro
            </button>
          </div>
        </section>
      )}
      <section className="priv-bloco">
        <h3>Pedidos atendidos</h3>
        <CorpoDaLista q={lista} oque="os pedidos do titular" vazio={(lista.data?.items ?? []).length === 0 ? <p className="muted small">Nenhum pedido do titular registrado.</p> : null}>
          <ul className="priv-lista">
            {(lista.data?.items ?? []).map((s) => (
              <li key={s.id}>
                <b>{resultadoLabel[s.resultado] ?? s.resultado}</b>
                <small>
                  Pedido em {dataBR(s.solicitada_em)} · prazo {dataBR(s.prazo_em)} · atendido em {dataHoraBR(s.atendida_em)} {s.no_prazo ? "(no prazo)" : "(fora do prazo)"} · {s.por_nome || "Sistema"}
                  {s.solicitante ? ` · ${s.solicitante}` : ""}
                </small>
                {s.motivo && <small>{s.motivo}</small>}
              </li>
            ))}
          </ul>
        </CorpoDaLista>
      </section>
      <Modal
        open={anon}
        onClose={() => setAnon(false)}
        title="Anonimizar cadastro"
        footer={
          <>
            <button className="btn ghost" onClick={() => setAnon(false)}>
              Cancelar
            </button>
            <button className="btn danger" disabled={ocupado || conf.trim().toUpperCase() !== `ANONIMIZAR ${codigo}`} onClick={anonimizar} data-testid="priv-confirmar">
              Anonimizar
            </button>
          </>
        }
      >
        <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>Esta ação não tem desfazer. Para confirmar, digite ANONIMIZAR {codigo}.</p>
        <Field label="Confirmação">
          <input value={conf} onChange={(e) => setConf(e.target.value)} autoComplete="off" data-testid="priv-confirmacao" />
        </Field>
      </Modal>
      <Modal open={!!recusa} onClose={() => setRecusa(null)} title="Cadastro não anonimizado" footer={<button className="btn primary" onClick={() => setRecusa(null)}>Entendi</button>}>
        <p style={{ margin: "0 0 8px", color: "var(--text-2)" }}>O cadastro foi mantido e as promoções por e-mail e mensagem foram bloqueadas.</p>
        <ul>
          {(recusa ?? []).map((m) => (
            <li key={m}>{m}</li>
          ))}
        </ul>
      </Modal>
    </div>
  );
}
