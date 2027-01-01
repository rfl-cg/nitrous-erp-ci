// Folha «Filtrar contas a pagar» / «Filtrar contas a receber» no celular (CEL-13A, desenho `filtro.webp`).
// Trabalha num rascunho: a lista só muda no «Exibir N contas», com validação no servidor (`networkMode: "always"`).
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";
import { useDebounced } from "../../../lib/debounce";
import { msgErro } from "../../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useReiniciarNaTela } from "../../../lib/estado-da-tela";
import { plural } from "../../../lib/format";
import { useCentros } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { api, useMe } from "../../../lib/session";
import { FolhaDeFiltros } from "../../../ui/celular/Folha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { Field, Input, Select } from "../../../ui/ui";
import { FiltroCampoExtra, useCamposExtras } from "../../cadastros/FiltroCampoExtra";
import { atalhosDePeriodo } from "../../estoque/comum";
import { CampoPlanoConta, CamposConta } from "../CamposConta";
import { contasDoPlano, dataBRd, EntidadeEscolhida, ENTIDADES, periodoDoMes, ROTA, TITULO, useFinContas, useFinFormas, useFinPlano, useFinSituacoes, type EntidadeTipo, type Periodo, type Tipo } from "../comum";
import { BUSCA_VAZIA, montarFiltrosApi, type Busca, type DocOrigem } from "../lancamentos-regras";
import "./financeiro-celular.css";

const PERSONALIZADO = "Personalizado";

type Props = {
  tipo: Tipo;
  periodo: Periodo;
  status: string;
  filtro: Busca;
  doc: DocOrigem | null;
  q: string;
  onFechar: () => void;
  aoAplicar: (novo: { periodo: Periodo; status: string; filtro: Busca; doc: DocOrigem | null }) => void;
};

export function FiltroLancamentosCelular({ tipo, periodo, status, filtro, doc, q, onFechar, aoAplicar }: Props) {
  const me = useMe();
  const qc = useQueryClient();
  const plano = useFinPlano();
  const centros = useCentros();
  const formas = useFinFormas();
  const contas = useFinContas();
  const situacoes = useFinSituacoes();
  const camposExtras = useCamposExtras("lancamento", true);

  const prefixo = `fin-filtro-rascunho:${tipo}`;
  const atalhos = atalhosDePeriodo(true).map((o) => ({ l: o.l, p: o.p() }));
  const doAtalhoInicial = atalhos.find((a) => a.p.de === periodo.de && a.p.ate === periodo.ate)?.l;

  const [rPeriodo, setRPeriodo] = useEstadoDaTela(`${prefixo}:periodo`, periodo);
  const [rStatus, setRStatus] = useEstadoDaTela(`${prefixo}:status`, status);
  const [rFiltro, setRFiltro] = useEstadoDaTela(`${prefixo}:filtro`, filtro);
  const [rDoc, setRDoc] = useEstadoDaTela(`${prefixo}:doc`, doc);
  const [erro, setErro] = useEstadoDaTela(`${prefixo}:erro`, "");
  const [personalizado, setPersonalizado] = useEstadoDaTela(`${prefixo}:pers`, !doAtalhoInicial);
  const [de, setDe] = useEstadoDaTela(`${prefixo}:de`, periodo.de);
  const [ate, setAte] = useEstadoDaTela(`${prefixo}:ate`, periodo.ate);

  const doAtalho = atalhos.find((a) => a.p.de === rPeriodo.de && a.p.ate === rPeriodo.ate)?.l;

  const sincronizarComAtual = (p: Periodo, s: string, f: Busca, d: DocOrigem | null) => {
    setRPeriodo(p);
    setRStatus(s);
    setRFiltro(f);
    setRDoc(d);
    setErro("");
    setPersonalizado(!atalhos.find((a) => a.p.de === p.de && a.p.ate === p.ate));
    setDe(p.de);
    setAte(p.ate);
  };
  // cada abertura parte do que está valendo na lista (pílula, período ou chip podem ter mudado com a folha fechada)
  useReiniciarNaTela(`${prefixo}:base`, [periodo, status, filtro, doc], () => sincronizarComAtual(periodo, status, filtro, doc));
  const fechar = () => {
    sincronizarComAtual(periodo, status, filtro, doc);
    onFechar();
  };

  const periodoCompleto = (): Periodo | null => {
    if (!personalizado) return rPeriodo;
    if (!de !== !ate) return null;
    return de ? { de, ate, rotulo: `${dataBRd(de)} a ${dataBRd(ate)}` } : { de: "", ate: "", rotulo: "Todo o período" };
  };

  const base = ROTA[tipo] as "/financeiro/contas-a-pagar";
  const previsto = periodoCompleto() ?? rPeriodo;
  const params = useDebounced(montarFiltrosApi(rFiltro, rStatus, previsto, rDoc), 300);
  const contar = (p: ReturnType<typeof montarFiltrosApi>) => ({
    queryKey: [tipo, "contagem", p, q],
    queryFn: () => api.call(api.client.GET(base, { params: { query: { ...p, q: q || undefined, page: 1, per_page: 1 } } })),
    retry: false as const,
  });
  // erro-silencioso: só a prévia no botão «Exibir»; qualquer recusa do servidor aparece na folha ao aplicar
  const contagem = useQuery(contar(params));
  const total = contagem.data?.total;

  const montado = useRef(true);
  useEffect(() => {
    montado.current = true;
    return () => {
      montado.current = false;
    };
  }, []);

  const { executar: aplicar } = useAcaoUnicaDaTela(`fin-filtro:${tipo}:aplicar`, async () => {
    setErro("");
    const pFinal = periodoCompleto();
    if (!pFinal) {
      setErro("Informe a data inicial e a data final do período.");
      return;
    }
    try {
      await qc.fetchQuery({ ...contar(montarFiltrosApi(rFiltro, rStatus, pFinal, rDoc)), staleTime: 5_000, networkMode: "always" });
    } catch (e) {
      if (!ehErroDeRede(e)) {
        setErro(msgErro(e, "Confira os valores informados."));
        return;
      }
    }
    if (!montado.current) return;
    sincronizarComAtual(pFinal, rStatus, rFiltro, rDoc);
    aoAplicar({ periodo: pFinal, status: rStatus, filtro: rFiltro, doc: rDoc });
  });

  const opcoesStatus = [
    { valor: "", rotulo: "Todas" },
    { valor: "em_aberto", rotulo: "Em aberto" },
    { valor: "atrasado", rotulo: "Vencidas" },
    { valor: "vencem_hoje", rotulo: "Vencem hoje" },
    { valor: "a_vencer", rotulo: "A vencer" },
    { valor: "parcial", rotulo: "Parcial" },
    { valor: "confirmado", rotulo: tipo === "pagar" ? "Pagas" : "Recebidas" },
    { valor: "cancelado", rotulo: "Canceladas" },
  ];

  const entLabel = ENTIDADES.find((x) => x.value === rFiltro.entidadeTipo)?.label ?? "Pessoa";

  return (
    <FolhaDeFiltros
      aberta
      titulo={`Filtrar ${TITULO[tipo].toLowerCase()}`}
      onFechar={fechar}
      onLimpar={() => {
        const pMes = periodoDoMes();
        setRPeriodo(pMes);
        setPersonalizado(false);
        setDe(pMes.de);
        setAte(pMes.ate);
        setRStatus("");
        setRFiltro(BUSCA_VAZIA(tipo));
        setRDoc(null);
        setErro("");
      }}
      onAplicar={() => void aplicar()}
      rotuloAplicar={total === undefined ? "Exibir contas" : `Exibir ${total} ${plural(total, "conta", "contas")}`}
    >
      <div className="fin-cel-filtros">
        <ErroApoio
          consultas={[
            [plano, OQUE.plano],
            [situacoes, OQUE.situacoes],
            [contas, OQUE.contas],
            [centros, OQUE.centros],
            [formas, OQUE.formas],
            [camposExtras, "os campos personalizados"],
          ]}
        />

        <div className="fin-cel-grupo">
          <span className="fin-cel-rotulo" aria-hidden="true">Período</span>
          <Pilulas
            rotulo="Período"
            opcoes={[...atalhos.map((a) => ({ valor: a.l, rotulo: a.l })), { valor: PERSONALIZADO, rotulo: PERSONALIZADO }]}
            valor={personalizado ? PERSONALIZADO : (doAtalho ?? null)}
            aoEscolher={(v) => {
              setPersonalizado(v === PERSONALIZADO);
              const p = atalhos.find((a) => a.l === v)?.p;
              if (!p) return;
              setRPeriodo(p);
              setDe(p.de);
              setAte(p.ate);
            }}
          />
          {personalizado && (
            <div className="fin-cel-par">
              <Field label="De">
                <Input type="date" value={de} onChange={(e) => setDe(e.target.value)} aria-label="De" />
              </Field>
              <Field label="Até">
                <Input type="date" value={ate} onChange={(e) => setAte(e.target.value)} aria-label="Até" />
              </Field>
            </div>
          )}
        </div>

        <div className="fin-cel-grupo">
          <span className="fin-cel-rotulo" aria-hidden="true">Situação da conta</span>
          <Pilulas rotulo="Situação da conta" opcoes={opcoesStatus} valor={rStatus} aoEscolher={(v) => setRStatus(v === rStatus ? "" : v)} />
        </div>

        <Field label="Entidade">
          <Select
            value={rFiltro.entidadeTipo}
            onChange={(e) => setRFiltro({ ...rFiltro, entidadeTipo: e.target.value as EntidadeTipo, entidadeId: "", entidadeNome: "" })}
            options={ENTIDADES}
          />
        </Field>
        <Field como="grupo" label={entLabel}>
          <div className="fin-cel-entidade-chip">
            <EntidadeEscolhida
              tipo={rFiltro.entidadeTipo}
              escolhida={rFiltro.entidadeId ? { nome: rFiltro.entidadeNome } : null}
              onPick={(p) => setRFiltro({ ...rFiltro, entidadeId: p.id, entidadeNome: p.nome })}
              onLimpar={() => setRFiltro({ ...rFiltro, entidadeId: "", entidadeNome: "" })}
              rotulo="Limpar"
              espalhado
            />
          </div>
        </Field>

        <div className="fin-cel-par">
          <Field label="Código">
            <Input inputMode="numeric" value={rFiltro.numero} onChange={(e) => setRFiltro({ ...rFiltro, numero: e.target.value })} />
          </Field>
          <Field label="Descrição">
            <Input value={rFiltro.descricao} onChange={(e) => setRFiltro({ ...rFiltro, descricao: e.target.value })} data-testid="filtro-descricao" />
          </Field>
        </div>

        <CampoPlanoConta valor={rFiltro} onChange={setRFiltro} contas={contasDoPlano(plano.data, tipo)} />

        <CamposConta
          valor={rFiltro}
          onChange={setRFiltro}
          situacoes={(situacoes.data ?? []).map((s) => ({ value: s.id, label: s.nome }))}
          contas={contas.data?.items ?? []}
          centros={centros.data ?? []}
          formas={formas.data ?? []}
          rotuloForma={tipo === "pagar" ? "Forma de pagamento" : "Forma de recebimento"}
          nfse={tipo === "receber"}
        />

        {(me.data?.lojas.length ?? 0) > 1 && (
          <Field label="Loja">
            <Select
              value={rFiltro.loja}
              onChange={(e) => setRFiltro({ ...rFiltro, loja: e.target.value })}
              options={[
                { value: "", label: me.data?.loja_atual?.nome ?? "Loja atual" },
                ...(me.data?.lojas ?? []).filter((l) => l.id !== me.data?.loja_atual?.id).map((l) => ({ value: l.id, label: l.nome })),
                { value: "todas", label: "Todas as lojas" },
              ]}
              aria-label="Loja"
              data-testid="filtro-loja"
            />
          </Field>
        )}

        <FiltroCampoExtra entidade="lancamento" todos ligado valor={rFiltro.campo} onChange={(campo) => setRFiltro({ ...rFiltro, campo })} />

        {erro && (
          <p className="fin-cel-erro" role="alert">
            {erro}
          </p>
        )}
      </div>
    </FolhaDeFiltros>
  );
}
