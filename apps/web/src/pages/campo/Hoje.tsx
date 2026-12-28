import { ArrowsClockwise, Briefcase, CalendarCheck, CaretDown, CaretRight, Check, CheckCircle, NavigationArrow, Phone, PhoneCall, Path as Route, WifiSlash } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { capitalizar, fmtDiaSemanaMes, hojeISO } from "../../lib/datas";
import { msgErroSimples } from "../../lib/erro";
import { escopoDe } from "../../lib/offline/armazem";
import { useRede } from "../../lib/offline/rede";
import { useCan, useMe } from "../../lib/session";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { Empty, Spinner, useToast } from "../../ui/ui";
import { abertosDaAgenda, oportunidadesDevidas, paradaFeita, resumirDia, retornosDoDia, textoPrazo, type ItemAgenda, type ItemDia } from "./hoje-regras";
import { enfileirarConclusao, useAgendaCampo, useConclusoesNaFila, useOportunidadesCampo } from "./hoje-local";
import { linkNavegar, telefoneLink, useGerarRoteiro, useRotaCampo, type ParadaVista } from "./rota-local";
import { alvoDaParada, useCheckinDaRota } from "./checkin-fluxo";
import { FaltaNoHoje, useMetasCampo } from "./meta-falta";
import { faltaDaMeta } from "./meta-regras";
import "./crm-campo.css";
import "./rota.css";
import "./hoje.css";

/** Uma parada da rota de hoje, resumida: o nome abre a ficha do cliente, o check-in abre aqui mesmo (VU-02) e a visita em andamento continua em «Minha rota». */
function Parada({ p, n, atual, onCheckin, onVer }: { p: ParadaVista; n: number; atual: boolean; onCheckin: () => void; onVer: () => void }) {
  const andamento = !!p.visita_id && !!p.em_andamento;
  const feita = paradaFeita(p);
  const contestada = p.visita_status === "contestada";
  return (
    <li className={`rt-stop hj-parada ${feita ? "feito" : ""} ${atual ? "agora" : ""} ${p.atrasada && !feita ? "atrasada" : ""}`} data-testid="hoje-parada" data-feita={feita ? "1" : "0"} data-atual={atual ? "1" : "0"}>
      <span className="rt-nn" aria-hidden="true">{feita ? <Check className="ic" weight="bold" /> : n}</span>
      <button type="button" className="hj-nome" onClick={onVer} data-testid="hoje-parada-ficha">
        <span className="rt-tx">
          <b>{p.nome}</b>
          <small>{[p.endereco, p.bairro].filter(Boolean).join(" · ") || "Sem endereço"}</small>
          <span className="crm-pills">
            {feita && <span className={`crm-pill ${contestada ? "w" : "ok"}`}>{contestada ? "Contestada" : "Visitado"}{p.naFila || p.checkoutNaFila ? " · na fila" : ""}</span>}
            {andamento && <span className="crm-pill w">Em andamento</span>}
            {p.atrasada && !feita && <span className="crm-pill d">Atrasada {p.atraso_dias} {p.atraso_dias === 1 ? "dia" : "dias"}</span>}
            {p.alertas_crm > 0 && !feita && <span className="crm-pill w">{p.alertas_crm} {p.alertas_crm === 1 ? "alerta do CRM" : "alertas do CRM"}</span>}
          </span>
        </span>
        <CaretRight className="ic" aria-hidden="true" />
        <span className="sr-only">Ver a ficha do cliente</span>
      </button>
      {!feita && (
        <div className="rt-acts hj-acts">
          {andamento ? (
            <Link to="/campo/rota" className={`btn ${atual ? "primary" : ""}`} data-testid="hoje-parada-abrir" aria-label={`Continuar a visita de ${p.nome}`}>Continuar visita</Link>
          ) : (
            <button type="button" className={`btn ${atual ? "primary" : ""}`} onClick={onCheckin} data-testid="hoje-parada-abrir" aria-label={`Fazer check-in em ${p.nome}`}>Fazer check-in</button>
          )}
          {p.lat != null && p.lng != null && !andamento && <a className="btn" href={linkNavegar({ lat: p.lat, lng: p.lng, nome: p.nome })} aria-label={`Navegar até ${p.nome}`}><NavigationArrow className="ic" />Navegar</a>}
          {p.telefone && !andamento && <a className="btn" href={telefoneLink(p.telefone)} aria-label={`Ligar para ${p.nome}`}><Phone className="ic" />Ligar</a>}
        </div>
      )}
    </li>
  );
}

/** Uma linha de retorno ou tarefa: o que é, de quem e o prazo; «Concluir» em um toque (a oportunidade abre em Oportunidades). */
function Linha({ it, hoje, tipo, onConcluir }: { it: ItemDia; hoje: string; tipo: "retorno" | "tarefa"; onConcluir?: (i: ItemDia) => void }) {
  const op = it.oport;
  const ag = it.item;
  const titulo = op ? op.titulo : ag!.titulo;
  const sub = op ? [op.cliente, op.proxima_acao || "Próxima ação"].filter(Boolean).join(" · ") : [ag!.pessoa_nome, ag!.descricao].filter(Boolean).join(" · ");
  const pode = !!ag && !!onConcluir && (!ag.somente_leitura || ag.pode_concluir);
  return (
    <li className={`hj-item ${it.atraso > 0 ? "atrasado" : ""}`} data-testid={`hoje-${tipo}`} data-origem={it.origem}>
      <span className="hj-ic" aria-hidden="true">{op ? <Briefcase className="ic" /> : tipo === "retorno" ? <PhoneCall className="ic" /> : <CalendarCheck className="ic" />}</span>
      <span className="rt-tx">
        <b>{titulo}</b>
        {sub && <small>{sub}</small>}
        <span className="crm-pills"><span className={`crm-pill ${it.atraso > 0 ? "d" : ""}`}>{textoPrazo(it.dia, hoje)}</span>{op && <span className="crm-pill">Oportunidade</span>}</span>
      </span>
      {op && <Link to="/campo/oportunidades" className="btn hj-bt" data-testid="hoje-abrir-oport" aria-label={`Abrir oportunidades: ${titulo}`}>Abrir</Link>}
      {pode && <button type="button" className="btn hj-bt" onClick={() => onConcluir!(it)} data-testid="hoje-concluir" aria-label={`Concluir ${tipo === "retorno" ? "o retorno" : "a tarefa"}: ${titulo}`}><Check className="ic" weight="bold" />Concluir</button>}
    </li>
  );
}

function Secao({ id, titulo, contagem, children }: { id: string; titulo: string; contagem?: number; children: ReactNode }) {
  return (
    <section className="hj-sec" aria-labelledby={`hj-${id}`} data-testid={`hoje-sec-${id}`}>
      <h2 id={`hj-${id}`} className="cp-lab hj-lab"><span>{titulo}</span>{contagem != null && <span className="hj-n num">{contagem}</span>}</h2>
      {children}
    </section>
  );
}

/**
 * Modo vendedor › Hoje (AG-11): o dia do vendedor em uma tela — a rota de hoje, os retornos a fazer (Agenda e oportunidades com a próxima ação vencida)
 * e as tarefas. Só lê o que já existe; funciona sem sinal com a rota baixada e as leituras guardadas, e concluir sem sinal entra na fila do campo.
 */
export function CampoHoje() {
  const { data: me } = useMe();
  const can = useCan();
  const toast = useToast();
  const rede = useRede();
  const qc = useQueryClient();
  const e = me ? escopoDe(me) : undefined;
  const hoje = hojeISO();
  const podeRota = can("rotas.visitar");
  const podeAgenda = can("agenda.ver");
  const rota = useRotaCampo(podeRota ? e : undefined);
  const agenda = useAgendaCampo(e, podeAgenda);
  // sem cadastro de funcionário (conta de gestor sem vendedor) a leitura não teria filtro e traria as oportunidades de todos: o «meu dia» fica sem elas
  const oport = useOportunidadesCampo(e, me?.funcionario_id ?? undefined, podeRota && !!me?.funcionario_id);
  const naFila = useConclusoesNaFila(e);
  useGerarRoteiro(e, { isLoading: rota.isLoading, refetch: rota.refetch }); // VU-01: traz as atrasadas e as da frequência sem abrir «Minha rota»
  // erro-silencioso: a linha da meta é um extra do dia; sem ela «Hoje» fica como era, e «Metas e ranking» mostra o erro da leitura
  const metas = useMetasCampo(e, podeRota && !!me?.funcionario_id);
  const { abrirCheckin, abrirFicha, folhas } = useCheckinDaRota(e, rota.rota, rota.dias);
  const [verFeitas, setVerFeitas] = useState(false);

  if (me && !podeRota && !podeAgenda) {
    return <div className="cp-pg"><Empty icon={<CalendarCheck className="ic lg" />} title="Sem acesso ao Hoje" text="Solicite ao administrador a liberação de «Fazer a própria rota de visitas» ou «Ver a agenda» no seu grupo de acesso." /></div>;
  }

  const paradas = rota.hoje?.paradas ?? [];
  const temMeta = !!faltaDaMeta(metas.data, hoje);
  const tarefas = abertosDaAgenda(agenda.itens, "tarefa", hoje, naFila);
  const retornos = retornosDoDia(abertosDaAgenda(agenda.itens, "retorno", hoje, naFila), oportunidadesDevidas(oport.itens, hoje));
  const resumo = resumirDia(paradas, retornos, tarefas);
  const atual = paradas.find((p) => !paradaFeita(p));
  const feitas = paradas.filter(paradaFeita).length;
  const cartaoDe = (p: ParadaVista) => <Parada key={p.id} p={p} n={paradas.indexOf(p) + 1} atual={p === atual} onCheckin={() => abrirCheckin(alvoDaParada(p, rota.hoje!))} onVer={() => abrirFicha({ cliente_id: p.cliente_id, nome: p.nome, parada: p })} />;
  const carregando = (podeRota && rota.isLoading) || (podeAgenda && agenda.isLoading) || (podeRota && oport.isLoading);
  const semNada = !carregando && paradas.length === 0 && retornos.length === 0 && tarefas.length === 0;
  const atualizando = rota.isFetching || agenda.isFetching || oport.isFetching;

  const concluir = async (it: ItemDia) => {
    const ag = it.item;
    if (!e || !ag) return;
    try {
      await enfileirarConclusao(e, { id: ag.id, ocorrencia: ag.ocorrencia || undefined });
      // tira já da lista guardada, para o item não voltar por um instante enquanto a releitura chega
      qc.setQueriesData<ItemAgenda[]>({ queryKey: ["campo", "hoje", "agenda"] }, (v) => v?.filter((x) => !(x.id === ag.id && (x.ocorrencia || "") === (ag.ocorrencia || ""))));
      toast(rede.online ? (ag.tipo === "retorno" ? "Retorno concluído" : "Tarefa concluída") : "Concluído neste aparelho · será enviado após a reconexão");
    } catch (x) {
      toast(msgErroSimples(x, "Não foi possível concluir."), "erro");
    }
  };
  const atualizar = () => void Promise.all([podeRota && rota.refetch(), podeAgenda && agenda.refetch(), podeRota && oport.refetch()]);
  const semSinalSemDado = (f: string | null) => f === "sem-sinal";

  return (
    <div className="cp-pg rt-pg hj-pg" data-testid="campo-hoje">
      <div className="rt-topo">
        <div className="hj-data"><b data-testid="hoje-data">{capitalizar(fmtDiaSemanaMes(`${hoje}T12:00:00`, "long"))}</b>{me && <small>{me.nome}</small>}</div>
        <button type="button" className={`cp-ib rt-atualizar ${atualizando ? "gira" : ""}`} aria-label="Atualizar o dia" onClick={atualizar} data-testid="hoje-atualizar">
          {rede.online ? <ArrowsClockwise className="ic" /> : <WifiSlash className="ic" />}
        </button>
      </div>
      {!rede.online && <p className="cp-nota rt-off" data-testid="hoje-offline"><WifiSlash className="ic" /> Sem conexão. Exibindo os dados salvos neste aparelho; as conclusões são enviadas automaticamente após a reconexão.</p>}

      <div className="hj-resumo" role="group" aria-label="Resumo do dia" data-testid="hoje-resumo">
        {podeRota && <div className="hj-tile" data-testid="hoje-tile-visitas"><span className="hj-v num">{resumo.visitasFeitas}<small>/{resumo.visitasTotal}</small></span><span className="hj-k">Visitas</span></div>}
        <div className="hj-tile" data-testid="hoje-tile-retornos"><span className="hj-v num">{resumo.retornos}</span><span className="hj-k">Retornos</span></div>
        {podeAgenda && <div className="hj-tile" data-testid="hoje-tile-tarefas"><span className="hj-v num">{resumo.tarefas}</span><span className="hj-k">Tarefas</span></div>}
      </div>
      {resumo.atrasados > 0 && <p className="crm-aviso warn hj-atraso" role="status" data-testid="hoje-atrasados"><CalendarCheck className="ic" /><span><b>{resumo.atrasados} {resumo.atrasados === 1 ? "item atrasado" : "itens atrasados"}</b> de dias anteriores. Conclua para removê-los da lista.</span></p>}

      <FaltaNoHoje r={metas.data} />

      {carregando && <div className="cp-centro"><Spinner /></div>}
      {semNada && !rota.falha && !agenda.falha && !oport.falha && <Empty icon={<CheckCircle className="ic lg" />} title="Nenhuma visita hoje" text="Não há visita, retorno ou tarefa para hoje. Use «Minha rota» para incluir um cliente ou abra o catálogo." action={<Link to="/campo/rota" className="btn">Abrir Minha rota</Link>} />}

      {podeRota && !rota.isLoading && (
        <Secao id="rota" titulo="Rota de hoje" contagem={paradas.length}>
          {rota.falha === "erro" ? <ErroCarregar q={{ error: rota.error, refetch: rota.refetch }} oque="a rota" /> : semSinalSemDado(rota.falha) ? (
            <Empty icon={<WifiSlash className="ic lg" />} title="Rota ainda não baixada" text="Abra a rota uma vez com conexão: ela fica salva neste aparelho durante o dia." />
          ) : paradas.length === 0 ? (
            <p className="crm-vazio" data-testid="hoje-rota-vazia">Nenhuma visita marcada para hoje.</p>
          ) : (
            <>
              {/* com meta, a linha «Faltam» toma o lugar desta contagem, que já está no resumo do topo (prévia aprovada) */}
              {!temMeta && (
                <div className="cp-card rt-prog" data-testid="hoje-progresso">
                  <div className="rt-prog-l"><b>{resumo.visitasFeitas} de {resumo.visitasTotal} {resumo.visitasTotal === 1 ? "visita" : "visitas"}</b><span>{resumo.proxima ? `Próxima: ${resumo.proxima}` : "Todas as visitas concluídas"}</span></div>
                  <div className="rt-track" role="progressbar" aria-valuemin={0} aria-valuemax={resumo.visitasTotal} aria-valuenow={resumo.visitasFeitas} aria-label="Visitas realizadas"><i style={{ transform: `scaleX(${resumo.visitasTotal ? resumo.visitasFeitas / resumo.visitasTotal : 0})` }} /></div>
                </div>
              )}
              {/* VU-31: as visitas feitas recolhidas, para o próximo cliente ficar à vista */}
              {feitas > 0 && (
                <button type="button" className="cp-card hj-feitas" aria-expanded={verFeitas} aria-controls="hj-feitas-lista" onClick={() => setVerFeitas((v) => !v)} data-testid="hoje-feitas">
                  <span className="rt-nn" aria-hidden="true"><Check className="ic" weight="bold" /></span>
                  <b>{feitas} {feitas === 1 ? "visita feita" : "visitas feitas"}</b>
                  <span className="hj-ver">{verFeitas ? "Ocultar" : "Ver"}<CaretDown className="ic" aria-hidden="true" /></span>
                </button>
              )}
              {feitas > 0 && <ul id="hj-feitas-lista" className="rt-stops" hidden={!verFeitas} data-testid="hoje-paradas-feitas">{paradas.filter(paradaFeita).map(cartaoDe)}</ul>}
              <ul className="rt-stops" data-testid="hoje-paradas">{paradas.filter((p) => !paradaFeita(p)).map(cartaoDe)}</ul>
              <Link to="/campo/rota" className="btn rt-big" data-testid="hoje-ver-rota"><Route className="ic" />Abrir Minha rota (mapa, ordem e semana)</Link>
            </>
          )}
        </Secao>
      )}

      {(podeAgenda || podeRota) && !(agenda.isLoading && oport.isLoading) && (
        <Secao id="retornos" titulo="Retornos" contagem={retornos.length}>
          {agenda.falha === "erro" ? <ErroCarregar q={{ error: agenda.error, refetch: agenda.refetch }} oque="os retornos da agenda" /> : oport.falha === "erro" ? <ErroCarregar q={{ error: oport.error, refetch: oport.refetch }} oque="as oportunidades" /> : retornos.length === 0 ? (
            <p className="crm-vazio" data-testid="hoje-retornos-vazio">{semSinalSemDado(agenda.falha) || semSinalSemDado(oport.falha) ? "Ainda não baixados neste aparelho. Abra «Hoje» uma vez com conexão." : "Nenhum retorno para hoje."}</p>
          ) : (
            <ul className="hj-lista" data-testid="hoje-retornos">{retornos.map((it) => <Linha key={it.chave} it={it} hoje={hoje} tipo="retorno" onConcluir={can("agenda.editar") ? (x) => void concluir(x) : undefined} />)}</ul>
          )}
        </Secao>
      )}

      {podeAgenda && !agenda.isLoading && (
        <Secao id="tarefas" titulo="Tarefas" contagem={tarefas.length}>
          {agenda.falha === "erro" ? null : tarefas.length === 0 ? (
            <p className="crm-vazio" data-testid="hoje-tarefas-vazio">{semSinalSemDado(agenda.falha) ? "Ainda não baixadas neste aparelho. Abra «Hoje» uma vez com conexão." : "Nenhuma tarefa em aberto."}</p>
          ) : (
            <ul className="hj-lista" data-testid="hoje-tarefas">{tarefas.map((it) => <Linha key={it.chave} it={it} hoje={hoje} tipo="tarefa" onConcluir={can("agenda.editar") ? (x) => void concluir(x) : undefined} />)}</ul>
          )}
        </Secao>
      )}
      {folhas}
    </div>
  );
}
