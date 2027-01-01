// Portal do contador no celular (CEL-15B, `/contador` e `/contador/empresa/$tenantId`).
// Usa os mesmos hooks de `contadorRegras.ts` (regra 8) e os moldes de `ui/celular/`.
import { SignOut } from "@phosphor-icons/react";
import { lazy, Suspense } from "react";
import { ehSemPermissao, msgErro } from "../../../lib/erro";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { Button, Empty, Field, Input, Spinner } from "../../../ui/ui";
import { useAbasTeclado } from "../../../ui/useAbasTeclado";
import { EstadoSemConexao15B } from "../../fiscal/celular/comum-15b";
import "../../../ui/celular/formulario.css";
import "../../fiscal/celular/cel-15b.css";
import "../contador.css";
import {
  ABAS_PORTAL,
  MSG_PADRAO_CONTADOR,
  rotuloSped,
  rotuloXML,
  useContadorCarteira,
  useContadorEmpresa,
  useSairContador,
} from "../contadorRegras";
import { Arquivos, Fechamento, Sped, SpedContrib } from "../Portal";

const Conferencia = lazy(() => import("../Conferencia").then((m) => ({ default: m.Conferencia })));
const PlanoDeContas = lazy(() => import("../Conferencia").then((m) => ({ default: m.PlanoDeContas })));
const PendenciasAba = lazy(() => import("../Conferencia").then((m) => ({ default: m.PendenciasAba })));

export function CarteiraCelular() {
  const { nav, mes, setMes, carteira } = useContadorCarteira();
  const { sair } = useSairContador();
  const { data, isPending, error } = carteira;
  const semRede = !data && (carteira.isPaused || (carteira.isError && ehErroDeRede(error)));

  return (
    <div className="f15b f15b-ctd-wrap">
      <Tela
        nome="contador-carteira"
        topo={<Topo titulo="Carteira" subtitulo="Portal do contador" acoes={[{ rotulo: "Sair", icone: SignOut, aoTocar: () => void sair() }]} />}
      >
        <section className="cel-cartao f15b-cartao">
          <p className="f15b-mudo">Empresas vinculadas ao escritório e andamento da competência.</p>
          <Field label="Competência">
            <Input type="month" value={mes} onChange={(e) => e.target.value && setMes(e.target.value)} />
          </Field>
        </section>

        {semRede ? (
          <EstadoSemConexao15B detalhe="A carteira do contador exige conexão." aoTentar={() => void carteira.refetch()} />
        ) : isPending ? (
          <EsqueletoLista />
        ) : error ? (
          <div className="f15b-erro" role="alert">{msgErro(error, MSG_PADRAO_CONTADOR)}</div>
        ) : data && data.empresas.length === 0 ? (
          <Empty title="Nenhuma empresa na carteira" text="Quando uma empresa convidar você e o convite for aceito, ela aparecerá aqui." />
        ) : (
          <div className="f15b-grupo">
            {data?.empresas.map((e) => (
              <article key={e.tenant_id} className="cel-cartao f15b-cartao" data-testid="carteira-empresa">
                <div>
                  <h2>{e.empresa}</h2>
                  <p className="f15b-mudo">{e.cnpj}{e.regime ? ` · ${e.regime}` : ""}</p>
                </div>
                <dl className="f15b-dl">
                  <div><dt>Notas de saída</dt><dd>{e.notas_saida}</dd></div>
                  <div><dt>Notas de entrada</dt><dd>{e.notas_entrada}</dd></div>
                  <div><dt>Pacote de XML</dt><dd><span className={`ctd-selo ${rotuloXML[e.xml_status]?.[1] ?? ""}`}>{rotuloXML[e.xml_status]?.[0] ?? e.xml_status}</span></dd></div>
                  <div><dt>SPED ICMS/IPI</dt><dd><span className={`ctd-selo ${rotuloSped[e.sped_icms_status]?.[1] ?? ""}`}>{rotuloSped[e.sped_icms_status]?.[0] ?? e.sped_icms_status}</span></dd></div>
                  <div><dt>Período</dt><dd><span className={`ctd-selo ${e.periodo_fechado ? "ok" : ""}`}>{e.periodo_fechado ? "Fechado" : "Aberto"}</span></dd></div>
                </dl>
                <div className="f15b-acoes">
                  <Button
                    type="button"
                    className="cel-bt primary"
                    onClick={() => nav({ to: "/contador/empresa/$tenantId", params: { tenantId: e.tenant_id }, search: { mes } as never })}
                  >
                    Abrir empresa
                  </Button>
                </div>
              </article>
            ))}
          </div>
        )}
      </Tela>
    </div>
  );
}

export function EmpresaCelular({ tenantId }: { tenantId: string }) {
  const { nav, mes, setMes, aba, setAba, recusado, falhaAbrir, tentarDeNovoAbrir, resumo } = useContadorEmpresa(tenantId);
  const { sair } = useSairContador();
  const abas = useAbasTeclado(ABAS_PORTAL.map(([k]) => k), aba);
  const r = resumo.data;
  const semRede = !r && !recusado && (
    (falhaAbrir !== null && ehErroDeRede(falhaAbrir)) ||
    resumo.isPaused ||
    (resumo.isError && ehErroDeRede(resumo.error))
  );
  const falhou = falhaAbrir !== null
    ? { error: falhaAbrir, refetch: tentarDeNovoAbrir }
    : estadoDaLista(resumo, false) === "erro" && !ehSemPermissao(resumo.error)
      ? resumo
      : null;

  return (
    <div className="f15b f15b-ctd-wrap">
      <Tela
        nome="contador-empresa"
        topo={
          <Topo
            titulo={r?.empresa ?? "Empresa"}
            subtitulo="Portal do contador"
            aoVoltar={() => void nav({ to: "/contador" })}
            acoes={[{ rotulo: "Sair", icone: SignOut, aoTocar: () => void sair() }]}
          />
        }
      >
        {recusado ? (
          <div className="f15b-erro" role="alert">{recusado}</div>
        ) : semRede ? (
          <EstadoSemConexao15B detalhe="Os dados da empresa exigem conexão." aoTentar={() => (falhaAbrir !== null ? tentarDeNovoAbrir() : void resumo.refetch())} />
        ) : falhou ? (
          <ErroCarregar q={falhou} oque="a empresa" />
        ) : !r ? (
          <EsqueletoLista />
        ) : (
          <>
            <section className="cel-cartao f15b-cartao">
              <p className="f15b-mudo">{r.lojas.map((l) => `${l.nome} · ${l.cnpj}${l.ie ? ` · IE ${l.ie}` : ""}`).join(" | ")}</p>
              <Field label="Competência">
                <Input type="month" value={mes} onChange={(e) => e.target.value && setMes(e.target.value)} />
              </Field>
            </section>

            <div className="tabs cel-partes f15b-abas" role="tablist" {...abas.lista}>
              {ABAS_PORTAL.map(([idAba, l]) => (
                <button
                  key={idAba}
                  type="button"
                  className={aba === idAba ? "tab active" : "tab"}
                  role="tab"
                  aria-selected={aba === idAba}
                  onClick={() => setAba(idAba)}
                  data-testid={`aba-${idAba}`}
                  {...abas.aba(idAba)}
                >
                  {l}
                </button>
              ))}
            </div>

            {aba === "arquivos" && <Arquivos mes={mes} resumo={r} />}
            {aba === "sped" && (<><Sped mes={mes} resumo={r} /><SpedContrib mes={mes} resumo={r} /></>)}
            <Suspense fallback={<Spinner />}>
              {aba === "conferencia" && <Conferencia mes={mes} resumo={r} />}
              {aba === "plano" && <PlanoDeContas resumo={r} />}
              {aba === "pendencias" && <PendenciasAba mes={mes} resumo={r} irPara={setAba} />}
            </Suspense>
            {aba === "fechamento" && <Fechamento mes={mes} resumo={r} />}
          </>
        )}
      </Tela>
    </div>
  );
}
