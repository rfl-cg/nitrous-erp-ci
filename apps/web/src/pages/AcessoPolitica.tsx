import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { dataHoraBR } from "../lib/format";
import { msgErro } from "../lib/erro";
import { api } from "../lib/session";
import { CorpoDaLista } from "../ui/CorpoDaLista";
import { ErroCarregar } from "../ui/ErroCarregar";
import { Empty, Field, Input, Modal, Spinner, Switch, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import "./GrupoMatriz.css";
import "./AcessoPolitica.css";
import { usePerguntaNoCelular } from "./secoesNoCelular";

// Aba «Histórico» dos grupos de acesso (PERM-24, docs/modulos/permissoes-v2.md §24.1): o rascunho do administrador com o impacto («3 pessoas
// perdem …»), a publicação (a quatro mãos, se a empresa quiser) e as versões publicadas com o diff legível e «Restaurar», que publica o
// snapshot antigo como versão nova (o histórico nunca se apaga). O rascunho nasce no editor de grupo («Salvar no rascunho»).

type Impacto = Schemas["PoliticaImpacto"];

function Linhas({ diff, testid }: { diff: Schemas["PoliticaGrupoDiff"][]; testid?: string }) {
  const linhas = diff.flatMap((d) => d.linhas);
  if (linhas.length === 0) return <p className="muted">Nenhuma alteração.</p>;
  return (
    <ul className="pol-linhas" data-testid={testid}>
      {linhas.map((l, i) => (
        <li key={i}>{l}</li>
      ))}
    </ul>
  );
}

function ResumoImpacto({ impacto }: { impacto: Impacto }) {
  return (
    <div data-testid="pol-impacto">
      {impacto.resumo.length === 0 ? <p className="muted">Esta alteração não altera o acesso de nenhuma pessoa.</p> : (
        <ul className="pol-linhas" data-testid="pol-impacto-resumo">
          {impacto.resumo.map((r) => (
            <li key={r}>{r}</li>
          ))}
        </ul>
      )}
      {impacto.avisos.map((a) => (
        <p key={a.codigo + a.texto} role={a.bloqueia ? "alert" : undefined} className={a.bloqueia ? "pol-aviso" : "muted"} data-testid={`pol-aviso-${a.codigo}`}>
          {a.bloqueia ? "Bloqueia: " : "Atenção: "}
          {a.texto}
        </p>
      ))}
    </div>
  );
}

export function AcessoHistorico() {
  const toast = useToast();
  const qc = useQueryClient();
  const rascunho = useQuery({ queryKey: ["politica-rascunho"], queryFn: () => api.call(api.client.GET("/acesso/politica/rascunho")) });
  // erro-silencioso: a faixa de revisões é um extra; sem ela a pessoa ainda publica e vê o rascunho
  const revisoes = useQuery({ queryKey: ["politica-revisoes"], queryFn: () => api.call(api.client.GET("/acesso/politica/revisoes")) });
  const versoes = useQuery({ queryKey: ["politica-versoes"], queryFn: () => api.call(api.client.GET("/acesso/politica/versoes")) });
  // erro-silencioso: a opção aparece desligada se não carregar, e o servidor é quem decide ao publicar
  const config = useQuery({ queryKey: ["politica-config"], queryFn: () => api.call(api.client.GET("/acesso/politica/configuracao")) });
  const [publicar, setPublicar] = useState<Schemas["PoliticaRascunho"] | null>(null);
  const [restaurar, setRestaurar] = useState<Schemas["PoliticaVersao"] | null>(null);
  const r = rascunho.data;
  const pergunta = usePerguntaNoCelular();
  const recarregar = () => {
    for (const k of ["politica-rascunho", "politica-revisoes", "politica-versoes"]) qc.invalidateQueries({ queryKey: [k] });
    qc.invalidateQueries({ queryKey: ["grupos"] });
    qc.invalidateQueries({ queryKey: ["me"] });
  };
  const descartar = async () => {
    try {
      await api.call(api.client.DELETE("/acesso/politica/rascunho"));
      recarregar();
      toast("Rascunho descartado.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível descartar o rascunho."), "erro");
    }
  };
  const { executar: execDescartar, ocupado: ocupadoDescartar } = useAcaoUnica(descartar);
  const trocarQuatroMaos = async (v: boolean) => {
    const texto = v ? "Passa a valer para todos que administram os grupos de acesso da empresa: publicar exige uma segunda pessoa." : "Passa a valer para todos que administram os grupos de acesso da empresa: uma só pessoa publica.";
    if (!(await pergunta.perguntar(v ? "Exigir duas pessoas para publicar?" : "Dispensar a segunda pessoa?", texto, "Alterar publicação"))) return;
    try {
      await api.call(api.client.PUT("/acesso/politica/configuracao", { body: { quatro_maos: v } }));
      qc.invalidateQueries({ queryKey: ["politica-config"] });
      qc.invalidateQueries({ queryKey: ["politica-rascunho"] });
      toast(v ? "A partir de agora, outra pessoa precisa confirmar cada publicação." : "A publicação voltou a exigir apenas uma pessoa.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível alterar a opção."), "erro");
    }
  };
  return (
    <div className="acesso-politica" data-testid="acesso-historico">
      {pergunta.node}
      <p className="muted">
        Editar um grupo pelo botão <b>Salvar no rascunho</b> não altera nada imediatamente: as alterações ficam aqui, com o impacto calculado, até a publicação. Cada publicação gera uma versão que pode ser restaurada.
      </p>

      <section className="pol-cartao" aria-label="Rascunho" data-testid="pol-rascunho">
        <h3>Meu rascunho</h3>
        {rascunho.isPending ? <Spinner /> : !r ? <ErroCarregar q={rascunho} oque="o rascunho" /> : !r.existe ? (
          <Empty title="Nenhum rascunho" text="Abra um grupo, faça as alterações e use «Salvar no rascunho»." />
        ) : (
          <RascunhoAberto r={r} aoPublicar={() => setPublicar(r)} aoDescartar={execDescartar} ocupado={ocupadoDescartar} />
        )}
      </section>

      {(revisoes.data ?? []).length > 0 && (
        <section className="pol-cartao" aria-label="Revisões pendentes" data-testid="pol-revisoes">
          <h3>Aguardando a sua confirmação</h3>
          {(revisoes.data ?? []).map((x) => (
            <div key={x.id} data-testid={`pol-revisao-${x.id}`}>
              <p>
                <b>{x.autor}</b> solicitou a publicação de {x.grupos.length} {x.grupos.length === 1 ? "grupo" : "grupos"}.
              </p>
              <Linhas diff={x.diff} />
              <div className="ap-acoes">
                <button className="btn primary" type="button" onClick={() => setPublicar(x)} data-testid={`pol-revisao-${x.id}-publicar`}>Revisar e publicar</button>
              </div>
            </div>
          ))}
        </section>
      )}

      <section className="pol-cartao" aria-label="Opção a quatro mãos">
        <div className="pol-opcao">
          <Switch checked={config.data?.quatro_maos ?? false} onChange={trocarQuatroMaos} label="Publicar a quatro mãos" />
          <span>
            <b>Publicar a quatro mãos</b>
            <br />
            <small className="muted">Quem redige o rascunho não o publica: outra pessoa que administra os grupos confirma.</small>
          </span>
        </div>
      </section>

      <section aria-label="Versões" data-testid="pol-versoes">
        <h3>Versões publicadas</h3>
        <CorpoDaLista q={versoes} oque="as versões" vazio={(versoes.data ?? []).length === 0 && !versoes.isError ? <Empty title="Nenhuma versão publicada ainda" text="A primeira publicação cria a versão 1." /> : undefined}>
          {(versoes.data ?? []).map((v) => (
            <div className="pol-versao" key={v.versao} data-testid={`pol-versao-${v.versao}`}>
              <div className="pol-versao-topo">
                <b>Versão {v.versao}</b>
                <span className="muted">{dataHoraBR(v.publicada_em)} · {v.autor}{v.revisor ? ` (confirmada por ${v.revisor})` : ""}</span>
                {v.restaura_versao != null && <span className="ap-chip">restaura a versão {v.restaura_versao}</span>}
              </div>
              {v.motivo && <p>{v.motivo}</p>}
              <Linhas diff={v.diff} testid={`pol-versao-${v.versao}-diff`} />
              <div className="ap-acoes">
                <button className="btn" type="button" onClick={() => setRestaurar(v)} data-testid={`pol-versao-${v.versao}-restaurar`}>Restaurar esta versão</button>
              </div>
            </div>
          ))}
        </CorpoDaLista>
      </section>

      {publicar && <PublicarModal r={publicar} aoFechar={() => setPublicar(null)} aoConcluir={() => { setPublicar(null); recarregar(); }} />}
      {restaurar && <RestaurarModal v={restaurar} aoFechar={() => setRestaurar(null)} aoConcluir={() => { setRestaurar(null); recarregar(); }} />}
    </div>
  );
}

function RascunhoAberto({ r, aoPublicar, aoDescartar, ocupado }: { r: Schemas["PoliticaRascunho"]; aoPublicar: () => void; aoDescartar: () => void; ocupado: boolean }) {
  const impacto = useQuery({ queryKey: ["politica-impacto", r.id, r.atualizado_em], queryFn: () => api.call(api.client.GET("/acesso/politica/rascunho/impacto")) });
  const aguardando = r.estado === "aguardando_revisao";
  return (
    <>
      <p>
        {r.grupos.length} {r.grupos.length === 1 ? "grupo" : "grupos"} no rascunho
        {aguardando && <span className="ap-chip" data-testid="pol-rascunho-estado"> aguardando a confirmação de outra pessoa</span>}
      </p>
      <Linhas diff={r.diff} testid="pol-rascunho-diff" />
      {r.desatualizados.length > 0 && (
        <p role="alert" className="pol-aviso" data-testid="pol-desatualizado">
          Alterado após a inclusão no rascunho: {r.desatualizados.join(", ")}. Descarte o rascunho e refaça a partir da versão atual.
        </p>
      )}
      {impacto.isPending ? <Spinner /> : !impacto.data ? <ErroCarregar q={impacto} oque="o impacto" /> : <ResumoImpacto impacto={impacto.data} />}
      <div className="ap-acoes">
        <button className="btn primary" type="button" disabled={aguardando || (impacto.data?.bloqueia ?? false) || r.desatualizados.length > 0} onClick={aoPublicar} data-testid="pol-publicar">
          {r.quatro_maos ? "Enviar para revisão" : "Publicar"}
        </button>
        <button className="btn" type="button" disabled={ocupado} aria-busy={ocupado} onClick={aoDescartar} data-testid="pol-descartar">Descartar rascunho</button>
      </div>
    </>
  );
}

function PublicarModal({ r, aoFechar, aoConcluir }: { r: Schemas["PoliticaRascunho"]; aoFechar: () => void; aoConcluir: () => void }) {
  const toast = useToast();
  const [motivo, setMotivo] = useState("");
  const [erro, setErro] = useState("");
  const impacto = useQuery({ queryKey: ["politica-impacto-de", r.id], queryFn: () => api.call(api.client.GET("/acesso/politica/rascunhos/{id}/impacto", { params: { path: { id: r.id } } })) });
  const publicar = async () => {
    setErro("");
    try {
      const p = await api.call(api.client.POST("/acesso/politica/rascunhos/{id}/publicar", { params: { path: { id: r.id } }, body: { motivo } }));
      toast(p.publicada ? `Versão ${p.versao?.versao} publicada.` : "Enviado para a confirmação de outra pessoa.");
      aoConcluir();
    } catch (e) {
      setErro(msgErro(e, "Não foi possível publicar."));
    }
  };
  const { executar, ocupado } = useAcaoUnica(publicar);
  const revisando = !r.proprio;
  return (
    <Modal open onClose={aoFechar} wide title={revisando ? `Revisar o rascunho de ${r.autor}` : r.quatro_maos ? "Enviar para revisão" : "Publicar a política"}
      footer={
        <>
          <button className="btn ghost" type="button" onClick={aoFechar}>Cancelar</button>
          <button className="btn primary" type="button" disabled={ocupado || motivo.trim().length < 3 || (impacto.data?.bloqueia ?? true)} aria-busy={ocupado} onClick={executar} data-testid="pol-publicar-confirmar">
            {r.quatro_maos && !revisando ? "Enviar para revisão" : "Publicar"}
          </button>
        </>
      }>
      <div data-testid="pol-publicar-modal">
        <Linhas diff={r.diff} />
        {impacto.isPending ? <Spinner /> : !impacto.data ? <ErroCarregar q={impacto} oque="o impacto" /> : <ResumoImpacto impacto={impacto.data} />}
        <Field label="Motivo da publicação" req error={erro}>
          <Input value={motivo} maxLength={500} onChange={(e) => setMotivo(e.target.value)} data-testid="pol-motivo" />
        </Field>
      </div>
    </Modal>
  );
}

function RestaurarModal({ v, aoFechar, aoConcluir }: { v: Schemas["PoliticaVersao"]; aoFechar: () => void; aoConcluir: () => void }) {
  const toast = useToast();
  const [motivo, setMotivo] = useState("");
  const [erro, setErro] = useState("");
  const impacto = useQuery({ queryKey: ["politica-impacto-versao", v.versao], queryFn: () => api.call(api.client.GET("/acesso/politica/versoes/{versao}/impacto", { params: { path: { versao: v.versao } } })) });
  const restaurar = async () => {
    setErro("");
    try {
      const p = await api.call(api.client.POST("/acesso/politica/versoes/{versao}/restaurar", { params: { path: { versao: v.versao } }, body: { motivo } }));
      toast(p.publicada ? `A versão ${v.versao} foi restaurada como versão ${p.versao?.versao}.` : "A restauração aguarda a confirmação de outra pessoa.");
      aoConcluir();
    } catch (e) {
      setErro(msgErro(e, "Não foi possível restaurar."));
    }
  };
  const { executar, ocupado } = useAcaoUnica(restaurar);
  return (
    <Modal open onClose={aoFechar} wide title={`Restaurar a versão ${v.versao}`}
      footer={
        <>
          <button className="btn ghost" type="button" onClick={aoFechar}>Cancelar</button>
          <button className="btn primary" type="button" disabled={ocupado || motivo.trim().length < 3 || (impacto.data?.bloqueia ?? true)} aria-busy={ocupado} onClick={executar} data-testid="pol-restaurar-confirmar">Restaurar</button>
        </>
      }>
      <div data-testid="pol-restaurar-modal">
        <p className="muted">Publica o estado dos grupos dessa versão como uma versão nova. O histórico não é excluído.</p>
        {impacto.isPending ? <Spinner /> : !impacto.data ? <ErroCarregar q={impacto} oque="o impacto" /> : (
          <>
            <Linhas diff={impacto.data.diff} />
            <ResumoImpacto impacto={impacto.data} />
          </>
        )}
        <Field label="Motivo da restauração" req error={erro}>
          <Input value={motivo} maxLength={500} onChange={(e) => setMotivo(e.target.value)} data-testid="pol-restaurar-motivo" />
        </Field>
      </div>
    </Modal>
  );
}
