// Minha agenda e Agenda da equipe no celular (CEL-18, desenho `agenda.webp`): o dia primeiro, a faixa da semana e o anotar rápido.
// Só apresenta: o estado, as consultas e as gravações são os do `useAgenda`; detalhe, formulário e janelas ficam em `Agenda.tsx`.
import { CalendarCheck, CaretLeft, CaretRight, CheckSquare, DotsThreeVertical, Funnel, GearSix, GoogleLogo, MicrosoftOutlookLogo, PhoneCall, Plus, User, UsersThree } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { Folha, FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { barraCriaNaTela } from "../../../shell/celular/barra-regras";
import { SemConexao } from "../../../ui/celular/Estados";
import { useVoltar } from "../../../ui/celular/MolduraCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, type AcaoTopo } from "../../../ui/celular/Topo";
import { ErroCarregar, ErroOpcoes } from "../../../ui/ErroCarregar";
import { Spinner } from "../../../ui/ui";
import { AnotarRapido } from "../AnotarRapido";
import { addMeses, chaveItem, diaLongo, diasDaLista, diasDe, diaSemana, DOW, inicioSemana, passo, tituloDaVisao, VISOES, type Item } from "../comum";
import { AgendaVazia, AvisoDeCamadas, Lateral, Legenda, Linha, Lista, Mes, SeletorDeLoja } from "../pecas";
import type { EstadoDaAgenda } from "../useAgenda";
import "../../../ui/celular/pagina.css";
import "./agenda-celular.css";

export default function AgendaCelular({ equipe, agenda }: { equipe: boolean; agenda: EstadoDaAgenda }) {
  const {
    can, hoje, prefs, v, setVisao, ref0, setRef, ocultasAtuais, alternar, pessoasSel, alternarPessoa, lojaSel, setLojaSel, me,
    setDetalhe, filtros, setFiltros, setAssinar, setGoogle, verMais, setVerMais,
    selecionado, setSelecionado, base, dados, falhou, semConexao, pessoas, itens, camadas, concluirRapido, novo,
  } = agenda;
  const nav = useNavigate();
  const voltar = useVoltar();
  const [mais, setMais] = useEstadoDaTela("agenda:mais", false);
  const podeCriar = can("agenda.editar") && !equipe;
  const ir = (to: string) => void nav({ to: to as never });
  const concluir = (it: Item) => concluirRapido.mutate(it);

  const troca: AcaoTopo | undefined = can("agenda.equipe.ver")
    ? equipe
      ? { rotulo: "Minha agenda", icone: User, aoTocar: () => ir("/agenda"), testid: "agenda-trocar" }
      : { rotulo: "Agenda da equipe", icone: UsersThree, aoTocar: () => ir("/agenda/equipe"), testid: "agenda-trocar" }
    : undefined;
  const acoes: AcaoDaFolha[] = [
    ...(equipe
      ? []
      : [
          { rotulo: "Assinar no meu calendário", icone: CalendarCheck, aoTocar: () => setAssinar(true), testid: "agenda-assinar" },
          { rotulo: "Google Agenda", icone: GoogleLogo, aoTocar: () => setGoogle("google"), testid: "agenda-google-abrir" },
          { rotulo: "Outlook", icone: MicrosoftOutlookLogo, aoTocar: () => setGoogle("microsoft"), testid: "agenda-outlook-abrir" },
        ]),
    { rotulo: "Tarefas em aberto", icone: CheckSquare, aoTocar: () => ir("/agenda/tarefas") },
    { rotulo: "Retornos em aberto", icone: PhoneCall, aoTocar: () => ir("/agenda/retornos") },
    { rotulo: "Configurar a agenda", icone: GearSix, aoTocar: () => ir("/agenda/configuracoes") },
  ];

  const vazioDoPeriodo = <AgendaVazia equipe={equipe} onNovo={can("agenda.editar") ? () => novo({ dia: ref0 }) : undefined} />;
  const doDia = (d: string) => itens.filter((i) => i.dia === d);
  const linhas = (l: Item[]) => l.map((i) => <Linha key={chaveItem(i)} it={i} onAbrir={setDetalhe} onConcluir={concluir} />);
  // quem tem «Vender» ou «Ler código» no botão do meio da barra não recebe «Novo item» ali: para essas pessoas o botão flutuante fica
  const flutuante = podeCriar && !barraCriaNaTela({ can });

  return (
    <div className={`cel-pag ag-cel ${flutuante ? "com-fab" : ""}`}>
      <Tela
        nome={equipe ? "agenda-equipe" : "agenda"}
        topo={<Topo titulo={equipe ? "Agenda da equipe" : "Minha agenda"} aoVoltar={voltar} acoes={[troca, { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setMais(true), abre: "dialog", testid: "agenda-mais" }]} />}
      >
        <ErroOpcoes q={prefs} oque="as preferências da agenda" />
        {equipe && <ErroOpcoes q={pessoas} oque="a lista de pessoas" />}
        <div className="ag-cel-periodo">
          <button type="button" className="cel-topo-bt" onClick={() => setRef(passo(v, ref0, -1, verMais))} aria-label="Anterior" data-testid="agenda-anterior"><CaretLeft aria-hidden /></button>
          <h2 data-testid="agenda-titulo-visao">{tituloDaVisao(v, ref0, verMais)}</h2>
          <button type="button" className="cel-topo-bt" onClick={() => setRef(passo(v, ref0, 1, verMais))} aria-label="Próximo" data-testid="agenda-proximo"><CaretRight aria-hidden /></button>
          <button type="button" className="cel-link" onClick={() => { setRef(hoje); setSelecionado(hoje); }} data-testid="agenda-hoje">Hoje</button>
        </div>
        {(v === "dia" || v === "semana") && (
          <div className="ag-strip">
            {diasDe(inicioSemana(ref0), 7).map((d) => (
              <button key={d} type="button" className={[d === hoje && "today", d === ref0 && "sel"].filter(Boolean).join(" ")} aria-pressed={d === ref0} onClick={() => { setRef(d); setVisao("dia"); }} aria-label={diaLongo(d)}>
                {DOW[diaSemana(d)]}<b>{Number(d.slice(8))}</b>
              </button>
            ))}
          </div>
        )}
        <div className="ag-cel-visoes">
          <Pilulas rotulo="Visão" opcoes={VISOES.map((o) => ({ valor: o.v, rotulo: o.r, testid: `agenda-visao-${o.v}` }))} valor={v} aoEscolher={(o) => { setVisao(o); setVerMais(0); }} />
          <button type="button" className="cel-topo-bt" aria-label="Camadas e calendário" aria-haspopup="dialog" onClick={() => setFiltros(true)} data-testid="agenda-filtros"><Funnel aria-hidden /></button>
        </div>
        {podeCriar && <AnotarRapido aoRascunho={novo} />}

        {falhou ? (
          <ErroCarregar q={dados} oque="a agenda" />
        ) : semConexao ? (
          <SemConexao aoTentar={() => void dados.refetch()} />
        ) : !dados.data ? (
          <Spinner />
        ) : (
          <>
            <AvisoDeCamadas camadas={camadas} />
            {v === "lista" ? (
              <>
                <Lista dias={diasDe(base.de, diasDaLista(verMais))} itens={itens} onAbrir={setDetalhe} onConcluir={concluir} vazio={vazioDoPeriodo} />
                {verMais < 2 && <button type="button" className="btn cel-bt" onClick={() => setVerMais(verMais + 1)}>Ver mais 30 dias</button>}
              </>
            ) : v === "semana" ? (
              <Lista dias={diasDe(base.de, 7)} itens={itens} onAbrir={setDetalhe} onConcluir={concluir} vazio={vazioDoPeriodo} />
            ) : v === "mes" ? (
              <>
                <Mes ref0={ref0} itens={itens} hoje={hoje} selecionado={selecionado} onSelecionar={setSelecionado} onAbrir={setDetalhe} />
                <div className="ag-cal">
                  <div className="ag-lday">{diaLongo(selecionado)}</div>
                  {doDia(selecionado).length ? linhas(doDia(selecionado)) : <div className="ag-vazio"><p>Nenhum item neste dia.</p></div>}
                </div>
              </>
            ) : (
              <div className="ag-cal">
                <div className="ag-lday">{diaLongo(ref0)}{ref0 === hoje && <small>hoje</small>}</div>
                {doDia(ref0).length ? linhas(doDia(ref0)) : vazioDoPeriodo}
              </div>
            )}
            <Legenda camadas={camadas} />
          </>
        )}
      </Tela>
      {flutuante && <button type="button" className="ag-fab" onClick={() => novo({ dia: v === "mes" ? selecionado : ref0 })} aria-label="Novo item" data-testid="agenda-fab"><Plus size={24} aria-hidden /></button>}
      <FolhaDeAcoes aberta={mais} onFechar={() => setMais(false)} acoes={acoes} />
      <Folha aberta={filtros} titulo="Camadas e calendário" onFechar={() => setFiltros(false)}>
        <div className="ag-folha">
          {equipe && (me?.lojas.length ?? 0) > 1 && (
            <label className="ag-cel-loja">
              <span>Loja</span>
              <SeletorDeLoja lojas={me!.lojas} valor={lojaSel} aoMudar={setLojaSel} />
            </label>
          )}
          <Lateral ref0={ref0} onEscolher={(d) => { setRef(d); setSelecionado(d); setFiltros(false); }} camadas={camadas} ocultas={ocultasAtuais} onAlternar={alternar}
            pessoas={equipe ? pessoas.data : undefined} pessoasSel={pessoasSel} onPessoa={alternarPessoa} onMes={(n) => setRef(addMeses(ref0, n))} />
        </div>
      </Folha>
    </div>
  );
}
