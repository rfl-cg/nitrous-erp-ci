// A folha «Filtrar vendas» / «Filtrar orçamentos» (CEL-06, desenho `filtro`). Trabalha num rascunho: a lista só muda no
// «Exibir N», que já diz quantos documentos vão aparecer. Os campos e as regras são os da busca avançada do computador.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { useDebounced } from "../../../lib/debounce";
import { msgErro, msgErroSimples } from "../../../lib/erro";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { useCentros } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { api, useCan } from "../../../lib/session";
import { useVisoes } from "../../../lib/useVisoes";
import { FolhaDeFiltros } from "../../../ui/celular/Folha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { Field, Switch, useToast } from "../../../ui/ui";
import { useAcaoUnica } from "../../../ui/useAcaoUnica";
import { atalhosDePeriodo } from "../../estoque/comum";
import { CampoLoja, CamposDaBusca, CamposDeValor, CampoVendedor, ErroDosCamposExtras } from "../CamposDaBusca";
import { dataBRd, ETAPA, useCanais, useMotivosPerda, useSituacoesPedido, type Etapa } from "../comum";
import { consultaDaLista, estadoInicial, visaoDaLista, type EstadoDaLista } from "../filtrosDaLista";

const PERSONALIZADO = "Personalizado";

type Props = {
  etapa: Etapa;
  estado: EstadoDaLista;
  /** As informações que a lista mostra, para a visão salva guardar junto. */
  colunas: string[];
  onFechar: () => void;
  aoAplicar: (e: EstadoDaLista) => void;
};

export function FiltroDoCelular({ etapa, estado, colunas, onFechar, aoAplicar }: Props) {
  const E = ETAPA[etapa];
  const can = useCan();
  const toast = useToast();
  const situacoes = useSituacoesPedido(etapa);
  const canais = useCanais();
  const motivos = useMotivosPerda();
  const centros = useCentros({ retry: false });
  const visoes = useVisoes(etapa === "venda" ? "vendas" : "orcamentos");
  const [r, setR] = useState(estado);
  const muda = (m: Partial<EstadoDaLista>) => setR((x) => ({ ...x, ...m }));

  const atalhos = atalhosDePeriodo(true).map((o) => ({ l: o.l, p: o.p() }));
  const doAtalho = atalhos.find((a) => a.p.de === r.periodo.de && a.p.ate === r.periodo.ate)?.l;
  const [personalizado, setPersonalizado] = useState(!doAtalho);
  const [de, setDe] = useState(r.periodo.de);
  const [ate, setAte] = useState(r.periodo.ate);

  const [salvar, setSalvar] = useState(false);
  const [nome, setNome] = useState("");
  const [equipe, setEquipe] = useState(false);
  const [erro, setErro] = useState("");

  /** O rascunho com as datas digitadas; `null` quando falta uma delas. */
  const completo = (): EstadoDaLista | null => {
    if (!personalizado) return r;
    if (!de !== !ate) return null;
    return { ...r, periodo: de ? { de, ate, rotulo: `${dataBRd(de)} a ${dataBRd(ate)}` } : { de: "", ate: "", rotulo: "Todo o período" } };
  };

  const previsto = completo() ?? r;
  const consulta = useDebounced(consultaDaLista(previsto, previsto.q), 300);
  const qc = useQueryClient();
  const contar = (q: typeof consulta) => ({ queryKey: [E.api, "contagem", q], queryFn: () => api.call(api.client.GET(E.api as "/vendas", { params: { query: { ...q, page: 1, per_page: 1 } } })), retry: false as const });
  // erro-silencioso: só o número no botão; o filtro recusado aparece na folha ao tocar em «Exibir»
  const contagem = useQuery(contar(consulta));
  const total = contagem.data?.total;
  const plural = E.plural.toLowerCase();

  const montado = useRef(true);
  useEffect(() => {
    montado.current = true;
    return () => {
      montado.current = false;
    };
  }, []);

  const { executar: aplicar } = useAcaoUnica(async () => {
    setErro("");
    const novo = completo();
    if (!novo) return setErro("Informe a data inicial e a data final do período.");
    // o que o servidor recusa (valor mal escrito) fica na folha, para corrigir; sem conexão a lista diz o que houve
    try {
      await qc.fetchQuery({ ...contar(consultaDaLista(novo, novo.q)), staleTime: 5_000, networkMode: "always" });
    } catch (e) {
      if (!ehErroDeRede(e)) return setErro(msgErro(e, "Confira os valores informados."));
      if (salvar) return setErro("Sem conexão. Salve o filtro quando a conexão voltar.");
    }
    if (!montado.current) return; // a pessoa fechou a folha enquanto a conferência corria
    if (salvar) {
      if (!nome.trim()) return setErro("Informe o nome do filtro.");
      try {
        await visoes.salvar.mutateAsync({ nome: nome.trim(), config: visaoDaLista(novo, colunas), compartilhada: equipe });
        toast("Visão salva");
      } catch (e) {
        return setErro(msgErroSimples(e, "Não foi possível salvar a visão."));
      }
    }
    aoAplicar(novo);
  });

  return (
    <FolhaDeFiltros
      aberta
      titulo={`Filtrar ${plural}`}
      onFechar={onFechar}
      onLimpar={() => {
        const limpo = { ...estadoInicial(), q: r.q };
        setR(limpo);
        setPersonalizado(false);
        setDe(limpo.periodo.de);
        setAte(limpo.periodo.ate);
        setErro("");
      }}
      onAplicar={() => void aplicar()}
      rotuloAplicar={total === undefined ? `Exibir ${plural}` : `Exibir ${total} ${total === 1 ? E.nome : plural}`}
    >
      <div className="vd-filtros">
        <div className="vd-grupo">
          <span className="vd-rotulo" aria-hidden="true">Período</span>
          <Pilulas
            rotulo="Período"
            opcoes={[...atalhos.map((a) => ({ valor: a.l, rotulo: a.l })), { valor: PERSONALIZADO, rotulo: PERSONALIZADO }]}
            valor={personalizado ? PERSONALIZADO : (doAtalho ?? null)}
            aoEscolher={(v) => {
              setPersonalizado(v === PERSONALIZADO);
              const p = atalhos.find((a) => a.l === v)?.p;
              if (!p) return;
              muda({ periodo: p });
              setDe(p.de);
              setAte(p.ate);
            }}
          />
          {personalizado && (
            <div className="vd-par">
              <Field label="De">
                <input type="date" value={de} onChange={(e) => setDe(e.target.value)} aria-label="De" />
              </Field>
              <Field label="Até">
                <input type="date" value={ate} onChange={(e) => setAte(e.target.value)} aria-label="Até" />
              </Field>
            </div>
          )}
        </div>
        <div className="vd-grupo">
          <span className="vd-rotulo" aria-hidden="true">Situação</span>
          <Pilulas
            rotulo="Situação"
            opcoes={(situacoes.data ?? []).map((s) => ({ valor: s.id, rotulo: s.nome + (s.exibir_listagem ? "" : " (oculta)") }))}
            valor={r.sit || null}
            aoEscolher={(v) => muda({ sit: v === r.sit ? "" : v })}
          />
        </div>
        {can("cadastros.funcionarios.ver") && <CampoVendedor f={r.f} aoMudar={(f) => muda({ f })} />}
        <CampoLoja f={r.f} aoMudar={(f) => muda({ f })} />
        <div className="vd-par">
          <CamposDeValor f={r.f} aoMudar={(f) => muda({ f })} />
        </div>
        <CamposDaBusca etapa={etapa} f={r.f} aoMudar={(f) => muda({ f })} cliente={r.cliente} aoEscolherCliente={(cliente) => muda({ cliente })} item={r.item} aoEscolherItem={(item) => muda({ item })} />
        <ErroApoio consultas={[[situacoes, OQUE.situacoes], [canais, OQUE.canais], ...(etapa === "orcamento" ? [[motivos, OQUE.motivosPerda] as const] : []), [centros, OQUE.centros]]} />
        <ErroDosCamposExtras etapa={etapa} />
        {!visoes.indisponivel && (
          <div className="vd-salvar">
            <div className="vd-salvar-topo">
              <div>
                <p>Salvar este filtro</p>
                <small>Disponível nos atalhos da lista</small>
              </div>
              <Switch checked={salvar} onChange={setSalvar} label="Salvar este filtro" />
            </div>
            {salvar && (
              <>
                <Field label="Nome do filtro">
                  <input type="text" value={nome} maxLength={60} onChange={(e) => setNome(e.target.value)} aria-label="Nome do filtro" />
                </Field>
                {can("visoes.compartilhar") && (
                  <label className="vd-marca">
                    <input type="checkbox" checked={equipe} onChange={(e) => setEquipe(e.target.checked)} />
                    Compartilhar com a equipe
                  </label>
                )}
              </>
            )}
          </div>
        )}
        {erro && <p className="vd-erro" role="alert">{erro}</p>}
      </div>
    </FolhaDeFiltros>
  );
}
