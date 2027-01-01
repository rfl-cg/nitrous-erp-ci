// Saldo flex no celular (CEL-08): configuração do gestor, saldo da equipe, extrato por mês e folha de ajuste.
import { Check, Scales } from "@phosphor-icons/react";
import { ehNaoEncontrado } from "../../../lib/erro";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, dataHoraBR } from "../../../lib/format";
import { useCan } from "../../../lib/session";
import { Folha } from "../../../ui/celular/Folha";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { Button, Empty, Field, Input, Select, Spinner, Switch } from "../../../ui/ui";
import { useAcaoUnica } from "../../../ui/useAcaoUnica";
import {
  sinalFlex,
  TIPOS_FLEX,
  ultimosMesesFlex,
  useFlexAjuste,
  useFlexConfigEditor,
  useFlexConfigQuery,
  useFlexEquipeQuery,
  useFlexExtratoQuery,
  type FlexConfig,
  type FlexSaldo,
} from "../flex-regras";
import "./pos-venda-celular.css";

export function FlexCelular() {
  const can = useCan();
  const gerir = can("vendas.flex.gerir");
  const ver = can("vendas.flex.ver") || gerir;
  const cfg = useFlexConfigQuery();
  const [quem, setQuem] = useEstadoDaTela("flex:quem", "");
  const [ajustando, setAjustando] = useEstadoDaTela<FlexSaldo | null>("flex:ajustando", null);

  return (
    <div className="c8-cel" data-testid="flex-pagina">
      <Tela nome="flex" topo={<Topo titulo="Saldo flex" />}>
        <p className="c8-mudo">
          Verba mensal do vendedor: uma parte do faturado e o excedente vendido acima do preço da tabela são creditados; o desconto além do teto é debitado do saldo, sem código do gerente enquanto houver saldo. O saldo é zerado na virada do mês.
        </p>
        <AvisoAtualizar q={cfg} />
        {estadoDaLista(cfg, !cfg.data) === "carregando" && <Spinner />}
        {estadoDaLista(cfg, !cfg.data) === "erro" && <ErroCarregar q={cfg} oque="a configuração do saldo flex" />}
        {cfg.data && gerir && <ConfigurarCelular cfg={cfg.data} />}
        {cfg.data && !cfg.data.ativo && !gerir && (
          <Empty icon={<Scales className="ic" />} title="O saldo flex está desativado" text="Quando a empresa ativar, o seu saldo do mês aparece aqui." />
        )}
        {cfg.data && (cfg.data.ativo || gerir) && (
          <>
            {ver && <EquipeCelular quem={quem} onExtrato={setQuem} onAjustar={setAjustando} podeAjustar={gerir} />}
            <ExtratoCelular funcionario={quem} />
          </>
        )}
      </Tela>
      <AjusteFolha saldo={ajustando} onClose={() => setAjustando(null)} />
    </div>
  );
}

function ConfigurarCelular({ cfg }: { cfg: FlexConfig }) {
  const { f, setF, erro, sujo, salvar } = useFlexConfigEditor(cfg);
  const gravar = useAcaoUnica(salvar);
  return (
    <section className="c8-bloco" aria-label="Configuração do saldo flex" data-testid="flex-config">
      <div className="c8-sw-linha">
        <div>
          <b>Saldo flex ativado</b>
          <small>Desativado, o desconto acima do teto exige o código do gerente.</small>
        </div>
        <Switch checked={f.ativo} onChange={(v) => setF({ ...f, ativo: v })} label="Saldo flex ativado" />
      </div>
      <div className="c8-sw-linha">
        <div>
          <b>Creditar o excedente sobre a tabela</b>
          <small>Vendas acima do preço da tabela somam a diferença ao saldo do vendedor.</small>
        </div>
        <Switch checked={f.credita_acima_tabela} onChange={(v) => setF({ ...f, credita_acima_tabela: v })} label="Creditar o excedente sobre a tabela" />
      </div>
      <div className="c8-par">
        <Field label="Verba sobre o faturado (%)">
          <Input className="num" inputMode="decimal" value={f.verba_pct} onChange={(e) => setF({ ...f, verba_pct: e.target.value.replace(/[^\d,.]/g, "") })} aria-label="Verba sobre o faturado em %" />
        </Field>
        <Field label="Teto de cada ajuste (R$)">
          <Input className="num" inputMode="decimal" value={f.ajuste_max} onChange={(e) => setF({ ...f, ajuste_max: e.target.value.replace(/[^\d,.]/g, "") })} aria-label="Teto de cada ajuste do gestor em R$" data-testid="flex-ajuste-max" />
        </Field>
      </div>
      {erro && <p className="erro-txt" role="alert">{erro}</p>}
      <Button type="button" className="cel-bt primary largo" carregando={gravar.ocupado} onClick={() => void gravar.executar()} disabled={!sujo || gravar.ocupado} data-testid="flex-salvar">
        <Check aria-hidden="true" />
        Salvar
      </Button>
    </section>
  );
}

function EquipeCelular({ quem, onExtrato, onAjustar, podeAjustar }: { quem: string; onExtrato: (id: string) => void; onAjustar: (s: FlexSaldo) => void; podeAjustar: boolean }) {
  const lista = useFlexEquipeQuery();
  const est = estadoDaLista(lista, (lista.data ?? []).length === 0);
  return (
    <Secao titulo="Equipe">
      <div data-testid="flex-equipe">
        <AvisoAtualizar q={lista} />
        {est === "carregando" ? (
          <Spinner />
        ) : est === "erro" ? (
          <ErroCarregar q={lista} oque="o saldo da equipe" />
        ) : est === "vazio" ? (
          <Empty title="Nenhum vendedor na equipe" />
        ) : (
          <ul className="cel-cartao cel-lista" aria-label="Saldo da equipe">
            {(lista.data ?? []).map((s) => (
              <li key={s.funcionario_id} className="c8-item-cartao" data-testid="flex-linha-equipe">
                <div className="c8-item-topo">
                  <div className="c8-item-info">
                    <strong>{s.nome}</strong>
                    {quem === s.funcionario_id && <small>Extrato em exibição</small>}
                  </div>
                  <div className="c8-item-fim">
                    <span className={`c8-item-valor ${sinalFlex(s.saldo)}`}>{brl(s.saldo)}</span>
                  </div>
                </div>
                <div className="c8-item-rodape">
                  <button type="button" className="btn ghost" onClick={() => onExtrato(s.funcionario_id)}>
                    Extrato
                  </button>
                  {podeAjustar && (
                    <button type="button" className="btn ghost" onClick={() => onAjustar(s)} data-testid="flex-ajustar">
                      Ajustar
                    </button>
                  )}
                </div>
              </li>
            ))}
          </ul>
        )}
      </div>
    </Secao>
  );
}

function ExtratoCelular({ funcionario }: { funcionario: string }) {
  const [periodo, setPeriodo] = useEstadoDaTela("flex:periodo", "");
  const q = useFlexExtratoQuery(funcionario, periodo);
  if (q.isPending) return <Spinner />;
  if (q.isError && !q.data) {
    if (ehNaoEncontrado(q.error)) {
      return <Empty icon={<Scales className="ic" />} title="Sem saldo para mostrar" text="O seu usuário não tem cadastro de funcionário. A equipe aparece acima para quem tem permissão." />;
    }
    return <ErroCarregar q={q} oque="o extrato do saldo flex" />;
  }
  const { resumo, items } = q.data;
  return (
    <Secao titulo={`Extrato de ${resumo.nome}`}>
      <div className="c8-pilha" data-testid="flex-extrato">
        <AvisoAtualizar q={q} />
        <div className="c8-resumo-2">
          <div className="c8-resumo-card c8-resumo-inteiro">
            <span>Saldo do mês</span>
            <strong className={sinalFlex(resumo.saldo)} data-testid="flex-saldo">{brl(resumo.saldo)}</strong>
          </div>
          <div className="c8-resumo-card">
            <span>Entradas do mês</span>
            <strong>{brl(resumo.entradas)}</strong>
          </div>
          <div className="c8-resumo-card">
            <span>Saídas do mês</span>
            <strong>{brl(resumo.saidas)}</strong>
          </div>
        </div>
        <Field label="Mês">
          <Select
            value={periodo || resumo.periodo}
            onChange={(e) => setPeriodo(e.target.value)}
            options={ultimosMesesFlex().map((m) => ({ value: m.value, label: m.label }))}
            aria-label="Mês do extrato"
          />
        </Field>
        {items.length === 0 ? (
          <Empty title="Nenhum movimento neste mês" text="O saldo é zerado a cada mês." />
        ) : (
          <ul className="cel-cartao cel-lista" aria-label="Movimentos do saldo flex" data-testid="flex-movimentos">
            {items.map((m) => (
              <li key={m.id} className="c8-item-cartao">
                <div className="c8-item-topo">
                  <div className="c8-item-info">
                    <strong>{TIPOS_FLEX[m.tipo] ?? m.tipo}</strong>
                    <small>{m.descricao || "—"}</small>
                    <small>{dataHoraBR(m.criado_em)}{m.por ? ` · ${m.por}` : ""}</small>
                  </div>
                  <div className="c8-item-fim">
                    <span className={`c8-item-valor ${sinalFlex(m.valor)}`}>{brl(m.valor)}</span>
                  </div>
                </div>
              </li>
            ))}
          </ul>
        )}
      </div>
    </Secao>
  );
}

function AjusteFolha({ saldo, onClose }: { saldo: FlexSaldo | null; onClose: () => void }) {
  const { valor, setValor, motivo, setMotivo, erros, salvando, salvar } = useFlexAjuste(saldo, onClose);
  const ajuste = useAcaoUnica(salvar);
  return (
    <Folha
      aberta={Boolean(saldo)}
      onFechar={onClose}
      titulo={`Ajustar o saldo de ${saldo?.nome ?? ""}`}
      rodape={
        <>
          <Button type="button" className="cel-bt alto" onClick={onClose}>Cancelar</Button>
          <Button
            type="button"
            className="cel-bt primary alto"
            carregando={salvando}
            disabled={salvando || !valor.trim() || motivo.trim().length < 3}
            onClick={() => void ajuste.executar()}
            data-testid="flex-confirmar-ajuste"
          >
            <Check aria-hidden="true" />
            Ajustar
          </Button>
        </>
      }
    >
      <div className="c8-pilha">
        <p className="c8-mudo">
          Saldo de agora: <b className="num">{brl(saldo?.saldo)}</b>. O ajuste é registrado no extrato com o seu nome e o motivo, e consta na auditoria. Use um valor negativo para reduzir o saldo.
        </p>
        <Field label="Valor (R$)" error={erros.valor}>
          <Input className="num" inputMode="decimal" value={valor} onChange={(e) => setValor(e.target.value.replace(/[^\d,.-]/g, ""))} placeholder="50,00 ou -20,00" aria-label="Valor do ajuste" />
        </Field>
        <Field label="Motivo" error={erros.motivo}>
          <Input value={motivo} maxLength={300} onChange={(e) => setMotivo(e.target.value)} placeholder="Ex.: bônus da meta de novembro" aria-label="Motivo do ajuste" />
        </Field>
      </div>
    </Folha>
  );
}
