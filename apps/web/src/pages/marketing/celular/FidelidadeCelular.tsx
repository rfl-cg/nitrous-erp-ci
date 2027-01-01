// Fidelidade no celular (CEL-16B): regras de pontos de uma loja por vez e o resgate de um cliente, sobre o mesmo
// extrato da ficha. O vale só é gerado depois de confirmado.
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, dataBR } from "../../../lib/format";
import { buscarClientesCadastro, RECENTES_CLIENTE } from "../../../lib/listas-apoio";
import { EsqueletoLista, SemConexao } from "../../../ui/celular/Estados";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { AvisoAtualizar, ErroCarregar } from "../../../ui/ErroCarregar";
import { Destaque } from "../../../ui/Sugestao";
import { Button, Field, Input, Select, Switch } from "../../../ui/ui";
import { BuscaSelect } from "../../itens/comum";
import { FidelidadeExtrato } from "../FidelidadeExtrato";
import { chaveDaConfig, useConfigLoja, useFidelidade, useResgate, type ConfigFidelidade } from "../fidelidade-regras";
import "../marketing.css";
import "./marketing-celular.css";

function RegrasDaLoja({ inicial, pode }: { inicial: ConfigFidelidade; pode: boolean }) {
  const { c, set, salvar, salvando, confirmNode } = useConfigLoja(inicial, { celular: true });
  return (
    <fieldset className="cel-cartao mk-cel-cartao fid-loja" disabled={!pode}>
      <legend className="sr-only">{inicial.loja_nome}</legend>
      <span className="mk-cel-check">
        <Switch checked={c.ativo} onChange={(v) => set("ativo", v)} label={`Programa de pontos ativado em ${inicial.loja_nome}`} />
        {c.ativo ? "Ativado" : "Desativado"}
      </span>
      {inicial.ativo && inicial.ativo_desde && (
        <p className="mk-cel-texto" data-testid="fid-ativo-desde">
          Ativo desde {dataBR(`${inicial.ativo_desde}T12:00:00`)}
        </p>
      )}
      <Field label="Pontos por R$ 1 vendido"><Input kind="decimal" value={c.pontos_por_real} onChange={(e) => set("pontos_por_real", e.target.value)} /></Field>
      <Field label="Pontos por vale"><Input kind="inteiro" value={c.pontos_resgate} onChange={(e) => set("pontos_resgate", e.target.value)} /></Field>
      <Field label="Valor do vale (R$)"><Input kind="moeda" value={c.valor_resgate} onChange={(e) => set("valor_resgate", e.target.value)} /></Field>
      <Field label="Validade dos pontos (meses)" hint="0 = não vencem"><Input kind="inteiro" value={c.validade_meses} onChange={(e) => set("validade_meses", e.target.value)} /></Field>
      <Field label="Avisar quantos dias antes" hint="0 = não avisa"><Input kind="inteiro" value={c.avisar_dias} onChange={(e) => set("avisar_dias", e.target.value)} /></Field>
      {pode && (
        <Button type="button" className="cel-bt primary" carregando={salvando} onClick={() => void salvar()}>
          Salvar regras
        </Button>
      )}
      {confirmNode}
    </fieldset>
  );
}

function Resgate({ configs }: { configs: ConfigFidelidade[] }) {
  const r = useResgate(configs, { celular: true });
  return (
    <Secao titulo="Pontos de um cliente">
      <div className="cel-cartao mk-cel-cartao">
        <Field como="div" label="Cliente">
          {r.cliente ? (
            <div className="busca-pick">
              <input value={r.cliente.nome} readOnly aria-label="Cliente selecionado" />
              <button type="button" className="btn" onClick={() => r.setCliente(null)}>Alterar</button>
            </div>
          ) : (
            <BuscaSelect label="Cliente" placeholder="Digite para buscar o cliente" buscar={buscarClientesCadastro} recentes={RECENTES_CLIENTE} render={(p, q) => <Destaque texto={p.nome} q={q} />} onPick={(p) => r.setCliente({ id: p.id, nome: p.nome })} />
          )}
        </Field>
        {r.cliente && <FidelidadeExtrato clienteId={r.cliente.id} />}
        {r.cliente && r.pode("marketing.fidelidade.resgatar") && r.cfg && (
          <>
            <Field label="Loja"><Select value={r.loja} onChange={(e) => r.setLoja(e.target.value)} options={configs.map((c) => ({ value: c.loja_id, label: c.loja_nome }))} /></Field>
            <Field label={`Vales de ${brl(r.cfg.valor_resgate)} (${r.cfg.pontos_resgate} pontos cada)`}><Input kind="inteiro" value={r.blocos} onChange={(e) => r.setBlocos(e.target.value)} /></Field>
            <Button type="button" className="cel-bt primary" carregando={r.resgatando} onClick={() => void r.resgatar()}>
              Gerar vale de {r.valor} ({r.pontos} pontos)
            </Button>
          </>
        )}
      </div>
      {r.confirmNode}
    </Secao>
  );
}

export default function FidelidadeCelular() {
  const { pode, q } = useFidelidade();
  const [loja, setLoja] = useEstadoDaTela("fid:loja-regras", "");
  const config = q.data?.find((c) => c.loja_id === loja) ?? q.data?.[0];

  return (
    <div className="mk-cel">
      <Tela nome="mk-fidelidade" topo={<Topo titulo="Fidelidade" />}>
        <div className="fid-page mk-cel-form">
          <p className="mk-cel-texto">
            Pontos por compra, com validade. O cliente troca os pontos por vale-compra, o mesmo crédito das devoluções. Apenas vendas com cliente geram pontos; o programa vem desativado em cada loja.
          </p>
          {!q.data && q.isPaused && !q.isError && <SemConexao detalhe="Conecte-se à internet para consultar as regras de pontos." />}
          {q.isLoading && <EsqueletoLista linhas={3} />}
          {!q.data && q.isError && <ErroCarregar q={q} oque="as regras de pontos" />}
          <AvisoAtualizar q={q} />
          {q.data && config && (
            <>
              <Secao titulo={`Regras de ${config.loja_nome}`}>
                {q.data.length > 1 && (
                  <Pilulas rotulo="Loja das regras" valor={config.loja_id} aoEscolher={setLoja} opcoes={q.data.map((c) => ({ valor: c.loja_id, rotulo: c.loja_nome }))} />
                )}
                <RegrasDaLoja key={chaveDaConfig(config)} inicial={config} pode={pode("marketing.fidelidade.editar")} />
              </Secao>
              <Resgate configs={q.data} />
            </>
          )}
        </div>
      </Tela>
    </div>
  );
}
