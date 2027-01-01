// Notificações no celular (CEL-18): busca, «Não lidas», os demais filtros numa folha e os avisos por dia. Um toque abre o registro.
// O estado, a consulta e as ações são os do `useNotificacoes`; as linhas, o estado vazio e a paginação também.
import { Checks, DotsThreeVertical, GearSix, Megaphone } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { diaISO, rotuloDia } from "../../lib/datas";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { CATEGORIAS, IMPORTANCIAS } from "../../shell/notificacoes-comum";
import { SemConexao } from "../../ui/celular/Estados";
import { FolhaDeAcoes, FolhaDeFiltros } from "../../ui/celular/Folha";
import { BuscaCelular } from "../../ui/celular/ListaCelular";
import { useVoltar } from "../../ui/celular/MolduraCelular";
import { Pilulas } from "../../ui/celular/Pilulas";
import { Tela } from "../../ui/celular/Tela";
import { Topo } from "../../ui/celular/Topo";
import { Microfone } from "../../ui/Microfone";
import { Field, Select } from "../../ui/ui";
import { EstadosDosAvisos, ListaDeAvisos, PERIODOS, RodapeDosAvisos, useNotificacoes } from "../useNotificacoes";
import "../../shell/notificacoes.css";
import "../notificacoes-pagina.css";
import "../../ui/celular/pagina.css";

// o dia do aparelho, o mesmo de «Hoje» e «Ontem»
const porDia = (iso: string) => rotuloDia(diaISO(iso, null));

export default function NotificacoesCelular() {
  const st = useNotificacoes(porDia);
  const { me, busca, setBusca, naoLidas, setNaoLidas, categoria, setCategoria, importancia, setImportancia, loja, setLoja, periodo, setPeriodo, data, todas, marcarTodas, mudou, node, semConexao, refetch } = st;
  const voltar = useVoltar();
  const nav = useNavigate();
  const [filtros, setFiltros] = useEstadoDaTela("notif:folha", false);
  const [mais, setMais] = useEstadoDaTela("notif:mais", false);
  const variasLojas = (me?.lojas.length ?? 0) > 1;
  const ativos = [categoria, importancia, loja, periodo].filter(Boolean).length;
  const ir = (to: string) => void nav({ to: to as never });
  const limpar = mudou(() => {
    setCategoria("");
    setImportancia("");
    setLoja("");
    setPeriodo("");
  });

  return (
    <div className="cel-pag notif-pagina">
      <Tela
        nome="notificacoes"
        topo={
          <Topo
            titulo="Notificações"
            aoVoltar={voltar}
            acoes={[
              { rotulo: "Preferências", icone: GearSix, aoTocar: () => ir("/notificacoes/preferencias"), testid: "notif-preferencias" },
              { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setMais(true), abre: "dialog", testid: "notif-mais" },
            ]}
          />
        }
      >
        <BuscaCelular
          rotulo="Buscar no título ou texto"
          valor={busca}
          aoMudar={setBusca}
          aoFiltrar={() => setFiltros(true)}
          filtrosAtivos={ativos}
          ditado={<Microfone aoTexto={setBusca} />}
          testid="notif-busca"
        />
        <Pilulas
          multipla
          rotulo="Filtro rápido"
          opcoes={[{ valor: "nao", rotulo: "Não lidas", quantidade: data?.nao_lidas || undefined, testid: "notif-nao-lidas" }]}
          valor={naoLidas ? ["nao"] : []}
          aoEscolher={(v) => mudou(() => setNaoLidas(v.length > 0))()}
        />
        {semConexao ? (
          <SemConexao aoTentar={() => void refetch()} />
        ) : (
          <>
            <EstadosDosAvisos st={st} />
            <ListaDeAvisos st={st} />
            <RodapeDosAvisos st={st} />
          </>
        )}
      </Tela>
      <FolhaDeFiltros aberta={filtros} titulo="Filtrar avisos" onFechar={() => setFiltros(false)} onLimpar={limpar} onAplicar={() => setFiltros(false)} rotuloAplicar={data ? `Exibir ${data.total} ${data.total === 1 ? "aviso" : "avisos"}` : "Aplicar filtros"}>
        <Field label="Categoria">
          <Select aria-label="Categoria" value={categoria} onChange={(e) => mudou(() => setCategoria(e.target.value))()} options={[{ value: "", label: "Categoria: todas" }, ...CATEGORIAS]} />
        </Field>
        <Field label="Importância">
          <Select aria-label="Importância" value={importancia} onChange={(e) => mudou(() => setImportancia(e.target.value))()} options={[{ value: "", label: "Importância: todas" }, ...IMPORTANCIAS]} />
        </Field>
        {variasLojas && (
          <Field label="Loja">
            <Select aria-label="Loja" value={loja} onChange={(e) => mudou(() => setLoja(e.target.value))()} options={[{ value: "", label: "Loja: todas" }, ...(me?.lojas ?? []).map((l) => ({ value: l.id, label: l.nome }))]} />
          </Field>
        )}
        <Field label="Período">
          <Select aria-label="Período" value={periodo} onChange={(e) => mudou(() => setPeriodo(e.target.value))()} options={PERIODOS} />
        </Field>
      </FolhaDeFiltros>
      <FolhaDeAcoes
        aberta={mais}
        onFechar={() => setMais(false)}
        acoes={[
          {
            rotulo: "Marcar todas como lidas",
            icone: Checks,
            aoTocar: () => void marcarTodas(),
            testid: "notif-marcar-todas",
            desabilitada: !data?.nao_lidas || todas.isPending,
            motivo: data && !data.nao_lidas ? "Todos os avisos já foram lidos" : undefined,
          },
          { rotulo: "Comunicados", icone: Megaphone, aoTocar: () => ir("/comunicados"), testid: "notif-comunicados" },
        ]}
      />
      {node}
    </div>
  );
}
