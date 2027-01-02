import { CalendarCheck, CaretLeft, CaretRight, Funnel, GoogleLogo, MicrosoftOutlookLogo, Plus } from "@phosphor-icons/react";
import { lazy } from "react";
import { EstadoDaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { Empty, Sheet, Spinner } from "../../ui/ui";
import { addMeses, diasDe, diasDaLista, inicioSemana, passo, tituloDaVisao, VISOES } from "./comum";
import { AnotarRapido } from "./AnotarRapido";
import { AssinarCalendario } from "./AssinarCalendario";
import { GoogleAgenda } from "./GoogleAgenda";
import { DetalheItem, FormularioItem } from "./Formulario";
import { AgendaVazia, AvisoDeCamadas, Grade, Lateral, Legenda, Lista, Mes, SeletorDeLoja } from "./pecas";
import { useAgenda, type EstadoDaAgenda } from "./useAgenda";
import "./agenda.css";

const AgendaCelular = lazy(() => import("./celular/AgendaCelular"));

/** Agenda: «Minha agenda» e «Agenda da equipe». */
export function Agenda({ equipe = false }: { equipe?: boolean }) {
  return (
    <EstadoDaTela>
      <Telas equipe={equipe} />
    </EstadoDaTela>
  );
}

// As janelas ficam fora das duas vistas: girar o aparelho ou estreitar a janela troca a vista sem apagar o que foi digitado nelas.
function Telas({ equipe }: { equipe: boolean }) {
  const agenda = useAgenda(equipe);
  const { detalhe, setDetalhe, form, setForm, assinar, setAssinar, google, setGoogle } = agenda;
  return (
    <>
      <VistaPorModo celular={<AgendaCelular equipe={equipe} agenda={agenda} />} mesa={<AgendaDeMesa equipe={equipe} agenda={agenda} />} />
      <AssinarCalendario aberto={assinar} onFechar={() => setAssinar(false)} />
      <GoogleAgenda provedor={google ?? "google"} aberto={google !== null} onFechar={() => setGoogle(null)} />
      <DetalheItem item={detalhe} onFechar={() => setDetalhe(null)} onEditar={(it) => { setDetalhe(null); setForm({ item: it }); }} />
      <FormularioItem aberto={!!form} onFechar={() => setForm(null)} item={form?.item} rascunho={form?.rascunho} />
    </>
  );
}

function AgendaDeMesa({ equipe, agenda }: { equipe: boolean; agenda: EstadoDaAgenda }) {
  const {
    can, modo, hoje, prefs, v, setVisao, ref0, setRef, ocultasAtuais, alternar, pessoasSel, alternarPessoa, lojaSel, setLojaSel, me,
    setDetalhe, filtros, setFiltros, setAssinar, setGoogle, verMais, setVerMais,
    selecionado, setSelecionado, base, dados, falhou, pessoas, itens, camadas, arrastar, concluirRapido, novo,
  } = agenda;
  const dias = v === "dia" ? [ref0] : diasDe(inicioSemana(ref0), 7);

  const vazio = <AgendaVazia equipe={equipe} onNovo={can("agenda.editar") ? () => novo({ dia: ref0 }) : undefined} />;

  const lateral = (
    <Lateral ref0={ref0} onEscolher={(d) => { setRef(d); setSelecionado(d); setFiltros(false); }} camadas={camadas} ocultas={ocultasAtuais} onAlternar={alternar}
      pessoas={equipe ? pessoas.data : undefined} pessoasSel={pessoasSel} onPessoa={alternarPessoa} onMes={(n) => setRef(addMeses(ref0, n))} />
  );

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Agenda</div>
          <h1>{equipe ? "Agenda da equipe" : "Minha agenda"}</h1>
        </div>
        <div className="actions">
          {!equipe && <button className="btn" onClick={() => setAssinar(true)} data-testid="agenda-assinar"><CalendarCheck className="ic" />Assinar no meu calendário</button>}
          {!equipe && <button className="btn" onClick={() => setGoogle("google")} data-testid="agenda-google-abrir"><GoogleLogo className="ic" />Google Agenda</button>}
          {!equipe && <button className="btn" onClick={() => setGoogle("microsoft")} data-testid="agenda-outlook-abrir"><MicrosoftOutlookLogo className="ic" />Outlook</button>}
          {can("agenda.editar") && !equipe && <button className="btn primary ag-novo-desk" onClick={() => novo({ dia: v === "mes" ? selecionado : ref0 })} data-testid="agenda-novo"><Plus className="ic" />Novo item</button>}
        </div>
      </div>
      {can("agenda.editar") && !equipe && <AnotarRapido aoRascunho={novo} />}
      {/* UX-44: a agenda abre com a visão e as camadas padrão; avisa que as preferências e a lista de pessoas não foram lidas */}
      <ErroOpcoes q={prefs} oque="as preferências da agenda" />
      {equipe && <ErroOpcoes q={pessoas} oque="a lista de pessoas" />}
      <div className="ag">
        {modo === "desktop" && lateral}
        <div style={{ minWidth: 0 }}>
          <div className="ag-tool">
            <button className="btn" onClick={() => { setRef(hoje); setSelecionado(hoje); }} data-testid="agenda-hoje">Hoje</button>
            <button className="ag-icon" onClick={() => setRef(passo(v, ref0, -1, verMais))} aria-label="Anterior" data-testid="agenda-anterior"><CaretLeft className="ic" /></button>
            <button className="ag-icon" onClick={() => setRef(passo(v, ref0, 1, verMais))} aria-label="Próximo" data-testid="agenda-proximo"><CaretRight className="ic" /></button>
            <h2 className="lbl" style={{ margin: "0 4px" }} data-testid="agenda-titulo-visao">{tituloDaVisao(v, ref0, verMais)}</h2>
            <span className="gap" />
            {equipe && (me?.lojas.length ?? 0) > 1 && <SeletorDeLoja lojas={me!.lojas} valor={lojaSel} aoMudar={setLojaSel} />}
            {modo !== "desktop" && <button className="btn" onClick={() => setFiltros(true)} data-testid="agenda-filtros"><Funnel className="ic" />Camadas</button>}
            <span className="seg" role="group" aria-label="Visão">
              {VISOES.map((o) => (
                <button key={o.v} type="button" aria-pressed={v === o.v} onClick={() => { setVisao(o.v); setVerMais(0); }} data-testid={`agenda-visao-${o.v}`}>{o.r}</button>
              ))}
            </span>
          </div>
          {falhou ? (
            <Empty title="Não foi possível carregar a agenda" text="Tente novamente em instantes." />
          ) : !dados.data ? (
            <Spinner />
          ) : (
            <>
              <AvisoDeCamadas camadas={camadas} />
              {v === "lista" ? (
                <>
                  <Lista dias={diasDe(base.de, diasDaLista(verMais))} itens={itens} onAbrir={setDetalhe} onConcluir={(it) => concluirRapido.mutate(it)} vazio={vazio} />
                  {verMais < 2 && <div style={{ textAlign: "center", marginTop: 12 }}><button className="btn" onClick={() => setVerMais(verMais + 1)}>Ver mais 30 dias</button></div>}
                </>
              ) : v === "mes" ? (
                <>
                  <Mes ref0={ref0} itens={itens} hoje={hoje} selecionado={selecionado} onSelecionar={(d) => setSelecionado(d)} onAbrir={setDetalhe} drag={arrastar} />
                </>
              ) : (
                <Grade dias={dias} itens={itens} hoje={hoje} onAbrir={setDetalhe} onNovo={(d, min) => can("agenda.editar") && !equipe && novo({ dia: d, horaIni: `${String(Math.floor(min / 60)).padStart(2, "0")}:${String(min % 60).padStart(2, "0")}` })} drag={arrastar} />
              )}
              <Legenda camadas={camadas} />
            </>
          )}
        </div>
      </div>
      {arrastar.dica && <div className="ag-dica" style={{ left: arrastar.dica.x, top: arrastar.dica.y }}>{arrastar.dica.texto}</div>}
      {can("agenda.editar") && !equipe && <button className="ag-fab" onClick={() => novo({ dia: ref0 })} aria-label="Novo item" data-testid="agenda-fab"><Plus size={24} /></button>}
      <Sheet open={filtros} onClose={() => setFiltros(false)} title="Camadas e calendário">
        <div className="ag-folha">{lateral}</div>
      </Sheet>
    </>
  );
}
