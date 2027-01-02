import { ArrowRight, CaretDown, CaretUp, DotsSixVertical, SlidersHorizontal, Warning, X } from "@phosphor-icons/react";
import { CatchBoundary } from "@tanstack/react-router";
import { memo, useEffect, useLayoutEffect, useRef } from "react";
import { registrarErroDaTela } from "../lib/observabilidade/iniciar";
import { useRelatosDisponiveis } from "../lib/observabilidade/relato-contexto";
import { entrando, trocar, useCrescer } from "./entrada";
import { IconeWidget } from "./icones";
import { dataCurta } from "../lib/datas";
import { Corpo } from "./widgets/Corpos";
import { NOME_TAMANHO, TAMANHOS, type DadoWidget, type ItemLayout, type Tamanho, type WidgetDef } from "./tipos";

export type AcoesEdicao = {
  mover: (uid: string, dir: -1 | 1) => void;
  tamanho: (uid: string, t: Tamanho) => void;
  opcoes: (uid: string) => void;
  remover: (uid: string) => void;
  arrastar: (e: React.PointerEvent, uid: string) => void;
  teclado: (e: React.KeyboardEvent, uid: string) => void;
};

export type WidgetProps = {
  item: ItemLayout;
  def: WidgetDef;
  dado: DadoWidget | undefined;
  indice: number;
  total: number;
  editando: boolean;
  comparar: string;
  /** Rótulo do período do painel («Este mês», «01/11 a 15/11»), mostrado no cabeçalho dos widgets que seguem o filtro. */
  periodo: string;
  arrastando: boolean;
  onAbrir: (rota: string) => void;
  onOpcao: (uid: string, o: Partial<ItemLayout["opcoes"]>) => void;
  onTentar: () => void;
  edicao: AcoesEdicao;
};

function Esqueleto({ grande }: { grande: boolean }) {
  return <div className="pn-skel" role="status" aria-busy="true" aria-label="Carregando">{grande && <i className="big" />}<i style={{ width: "80%" }} /><i style={{ width: "60%" }} /></div>;
}

function Falha({ onTentar }: { onTentar: () => void }) {
  return <div className="pn-erro"><b><Warning className="ic" />Não foi possível carregar</b>Os outros widgets continuam funcionando.<br /><button type="button" className="btn" onClick={onTentar}>Tentar novamente</button></div>;
}

/**
 * O corpo quebrou ao desenhar: só este widget mostra o erro. O `onCaughtError` da raiz já o manda ao Sentry; o registro daqui
 * cobre o SDK que ainda não tinha carregado (como na `TelaDeErro`) e não repete o evento (`registrarErroDaTela`).
 */
function Quebrou({ error, onTentar }: { error: unknown; onTentar: () => void }) {
  const disponivel = useRelatosDisponiveis();
  useEffect(() => { if (disponivel) registrarErroDaTela(error); }, [disponivel, error]);
  return <Falha onTentar={onTentar} />;
}

/** Moldura de um widget: cabeçalho (título, «Abrir» ou controles de edição) e corpo com os estados carregando, erro e dado. */
export const Widget = memo(function Widget({ item, def, dado, indice, total, editando, comparar, periodo, arrastando, onAbrir, onOpcao, onTentar, edicao }: WidgetProps) {
  const periodoProprio = item.opcoes.de && item.opcoes.ate ? `${dataCurta(item.opcoes.de)} a ${dataCurta(item.opcoes.ate)}` : "";
  const kpi = item.tipo.startsWith("kpi_");
  // os indicadores (S) não repetem o período, que está no filtro logo acima; gráficos e listas o mostram em cinza
  const segueFiltro = def.opcoes.some((o) => o.id === "de");
  const rotuloPeriodo = periodoProprio || (!kpi && segueFiltro ? periodo : "");
  const ref = useRef<HTMLElement>(null);
  const corpo = useRef<HTMLDivElement>(null);
  const ok = dado?.status === "ok";
  useCrescer(ref, ok);
  // troca de dado depois da primeira carga (período, opção, atualizar): transparência curta, sem recontar nem crescer
  const anterior = useRef(dado);
  useLayoutEffect(() => {
    const antes = anterior.current;
    anterior.current = dado;
    if (!antes || antes === dado || antes.status !== "ok" || !ok || editando || entrando() || !corpo.current) return;
    trocar(corpo.current);
  }, [dado]); // eslint-disable-line react-hooks/exhaustive-deps -- anima só quando chega dado novo; editando e ok não podem disparar a troca
  return (
    <article ref={ref} className={`pn-w ${arrastando ? "origem" : ""}`} data-uid={item.uid} data-tam={item.tamanho} data-tipo={item.tipo} aria-label={def.nome}>
      <div className="pn-head">
        <div className="pn-ctl">
          <button type="button" className="icon-btn pn-grip" data-acao="mover" aria-label={`Mover ${def.nome}: arraste, ou use as setas do teclado`}
            onPointerDown={(e) => edicao.arrastar(e, item.uid)} onKeyDown={(e) => edicao.teclado(e, item.uid)}>
            <DotsSixVertical className="ic" weight="bold" />
          </button>
        </div>
        <IconeWidget tipo={def.tipo} categoria={def.categoria} />
        <h3 className="pn-titulo" title={rotuloPeriodo ? `${def.nome} ${rotuloPeriodo}` : def.nome}>{def.nome}{rotuloPeriodo && <small>{rotuloPeriodo}</small>}</h3>
        <div className="pn-ctl">
          <button type="button" className="icon-btn pn-mv" data-acao="subir" aria-label={`Mover ${def.nome} para cima`} disabled={indice === 0} onClick={() => edicao.mover(item.uid, -1)}><CaretUp className="ic" /></button>
          <button type="button" className="icon-btn pn-mv" data-acao="descer" aria-label={`Mover ${def.nome} para baixo`} disabled={indice === total - 1} onClick={() => edicao.mover(item.uid, 1)}><CaretDown className="ic" /></button>
          <span className="pn-tam" role="group" aria-label={`Tamanho de ${def.nome}`}>
            {TAMANHOS.map((t) => <button key={t} type="button" data-acao={`tam-${t}`} aria-pressed={item.tamanho === t} disabled={!def.tamanhos.includes(t)} aria-label={`Tamanho ${NOME_TAMANHO[t]}`} onClick={() => edicao.tamanho(item.uid, t)}>{t}</button>)}
          </span>
          <button type="button" className="icon-btn" data-acao="opcoes" aria-label={`Opções de ${def.nome}`} onClick={() => edicao.opcoes(item.uid)}><SlidersHorizontal className="ic" /></button>
          <button type="button" className="icon-btn" data-acao="remover" aria-label={`Remover ${def.nome}`} onClick={() => edicao.remover(item.uid)}><X className="ic" /></button>
        </div>
        {def.rota && !editando && <button type="button" className="pn-ir" onClick={() => onAbrir(def.rota!)} aria-label={`Abrir ${def.nome} em detalhe`}>{def.tipo === "kpi_inativos" ? "Ver lista" : "Abrir"}<ArrowRight className="ic" weight="bold" /></button>}
      </div>
      <div className="pn-corpo" ref={corpo}>
        {!dado ? <Esqueleto grande={!kpi} /> : dado.status === "erro" ? <Falha onTentar={onTentar} /> : dado.status === "ok" ? (
          // chegou outro dado (ou de outro tipo): tenta desenhar de novo
          <CatchBoundary getResetKey={() => dado} errorComponent={({ error }) => <Quebrou error={error} onTentar={onTentar} />}>
            <Corpo def={def} item={item} dados={dado.dados} comparar={comparar} onAbrir={onAbrir} onOpcao={(o) => onOpcao(item.uid, o)} />
          </CatchBoundary>
        ) : null}
      </div>
    </article>
  );
});
