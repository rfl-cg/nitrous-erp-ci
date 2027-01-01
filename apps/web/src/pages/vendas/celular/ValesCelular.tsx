// Vale-compras no celular (CEL-08): lista com busca, filtro de situação, saldo ativo, folhas de emissão, detalhe e prorrogação.
import { ArrowsDownUp, CalendarPlus, Check, Plus, Ticket, Trash } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { fmtDataHora, hojeISO, somaDias } from "../../../lib/datas";
import { useDebouncedValor } from "../../../lib/debounce";
import { brl, plural } from "../../../lib/format";
import { buscarClientesCadastro, RECENTES_CLIENTE } from "../../../lib/listas-apoio";
import { useCan } from "../../../lib/session";
import { Folha } from "../../../ui/celular/Folha";
import { type Tom } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { CampoEscolhido } from "../../../ui/CampoEscolhido";
import { ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { Destaque } from "../../../ui/Sugestao";
import { Button, Empty, Field, Input, Select, Spinner } from "../../../ui/ui";
import { linhaClicavel } from "../../../ui/linhaClicavel";
import { BuscaSelect } from "../../itens/comum";
import { dataBRd, useConfigVendas } from "../comum";
import { BotoesComprovanteVale } from "../Vales";
import {
  SITUACAO_VALE,
  TIPO_MOV_VALE,
  useCancelarVale,
  useNovoVale,
  useProrrogarVale,
  useValesListaQuery,
  useVerValeQuery,
  valeComSaldo,
  valeProrrogavel,
  type ValeCompra,
} from "../vales-regras";
import "../../../ui/celular/ficha.css";
import "./pos-venda-celular.css";

const TOM_VALE: Record<ValeCompra["situacao"], Tom> = { ativo: "sucesso", vencido: "perigo", usado: "neutro", cancelado: "neutro" };

export function ValesListaCelular() {
  const can = useCan();
  const nav = useNavigate();
  const [q, setQ] = useEstadoDaTela("vales:busca", "");
  const busca = useDebouncedValor(q, 250);
  const [sit, setSit] = useEstadoDaTela("vales:situacao", "");
  const [novo, setNovo] = useEstadoDaTela("vales:novo", false);
  const [ver, setVer] = useEstadoDaTela<string | null>("vales:ver", null);
  const [prorrogar, setProrrogar] = useEstadoDaTela<ValeCompra | null>("vales:prorrogar", null);
  const lista = useValesListaQuery(busca, sit);
  const itens = lista.data?.items ?? [];
  const { cancelar, node } = useCancelarVale();
  const total = lista.data?.total ?? 0;

  return (
    <div className="c8-cel">
      <Tela
        nome="vale-compras"
        topo={
          <header className="cel-topo">
            <div className="cel-topo-titulo">
              <h1>Vale-compras</h1>
            </div>
            <button type="button" className="cel-topo-bt" aria-label="Trocas e devoluções" onClick={() => void nav({ to: "/vendas/devolucoes" })}>
              <ArrowsDownUp aria-hidden="true" />
            </button>
            {can("vendas.vales.criar") && (
              <button type="button" className="cel-topo-bt" aria-label="Novo vale" onClick={() => setNovo(true)} data-testid="novo-vale">
                <Plus aria-hidden="true" />
              </button>
            )}
          </header>
        }
      >
        <BuscaCelular rotulo="Código ou cliente" valor={q} aoMudar={setQ} />
        <Field label="Situação do vale">
          <Select
            value={sit}
            onChange={(e) => setSit(e.target.value)}
            placeholder="Todas"
            options={Object.entries(SITUACAO_VALE).map(([value, label]) => ({ value, label: value === "vencido" ? "Vencidos" : label }))}
            aria-label="Situação do vale"
          />
        </Field>
        {lista.data && total > 0 && (
          <TotalDaLista rotulo={`${total} ${plural(total, "vale", "vales")} · saldo ativo`} valor={brl(lista.data.saldo_total)} />
        )}
        <ListaCelular
          consulta={lista}
          oque="os vale-compras"
          rotulo="Vale-compras"
          itens={itens}
          chave={(v) => v.id}
          vazio={
            <Empty
              icon={<Ticket className="ic" />}
              title="Nenhum vale-compra"
              text="O vale é gerado em uma devolução ou troca, ou pode ser emitido avulso para um cliente ou para qualquer pessoa."
            />
          }
          linha={(v) => {
            const origem = v.origem === "devolucao" ? `Devolução nº ${v.devolucao_codigo ?? ""}` : v.origem === "fidelidade" ? "Pontos de fidelidade" : "Avulso";
            return (
              <li className="c8-item-cartao" data-testid="linha-vale" onClick={linhaClicavel(() => setVer(v.id)).onClick}>
                <div className="c8-item-topo">
                  <div className="c8-item-info">
                    <button type="button" className="c8-lp-btn" aria-haspopup="dialog" onClick={() => setVer(v.id)}>
                      <strong className="mono">{v.codigo}</strong>
                    </button>
                    <small>{v.cliente_nome || "Qualquer pessoa"} · {origem}</small>
                    <small data-testid="vale-validade">
                      {v.validade ? `Validade: ${dataBRd(v.validade)}` : "Não vence"} · Criado em {fmtDataHora(v.criado_em)}
                    </small>
                  </div>
                  <div className="c8-item-fim">
                    <span className="c8-item-valor">{brl(v.saldo)}</span>
                    <span className="cel-situacao" data-tom={TOM_VALE[v.situacao]}>{SITUACAO_VALE[v.situacao]}</span>
                  </div>
                </div>
                {can("vendas.vales.editar") && (valeProrrogavel(v) || valeComSaldo(v)) && (
                  <div className="c8-item-rodape">
                    {valeProrrogavel(v) && (
                      <button type="button" className="btn ghost" onClick={() => setProrrogar(v)} aria-label={`Prorrogar vale ${v.codigo}`}>
                        <CalendarPlus className="ic" aria-hidden="true" />
                        Prorrogar
                      </button>
                    )}
                    {valeComSaldo(v) && (
                      <button type="button" className="btn ghost" onClick={() => void cancelar(v)} aria-label={`Cancelar vale ${v.codigo}`}>
                        <Trash className="ic" aria-hidden="true" />
                        Cancelar
                      </button>
                    )}
                  </div>
                )}
              </li>
            );
          }}
        />
      </Tela>

      <NovoValeFolha open={novo} onClose={() => setNovo(false)} />
      <VerValeFolha id={ver} onClose={() => setVer(null)} onProrrogar={can("vendas.vales.editar") ? setProrrogar : undefined} />
      <ProrrogarValeFolha vale={prorrogar} onClose={() => setProrrogar(null)} />
      {node}
    </div>
  );
}

function NovoValeFolha({ open, onClose }: { open: boolean; onClose: () => void }) {
  // erro-silencioso: só o prazo padrão da dica do campo «Validade»; sem ele a dica diz «Vazio = não vence» e quem grava recebe o prazo do servidor
  const cfg = useConfigVendas();
  const prazo = cfg.data?.vale_validade_dias ?? 0;
  const { cliente, setCliente, valor, setValor, obs, setObs, validade, setValidade, erros, salvando, salvar } = useNovoVale(open, onClose);
  return (
    <Folha
      aberta={open}
      onFechar={onClose}
      titulo="Novo vale-compra"
      rodape={
        <>
          <Button type="button" className="cel-bt alto" onClick={onClose}>Cancelar</Button>
          <Button type="button" className="cel-bt primary alto" carregando={salvando} onClick={() => void salvar()} data-testid="emitir-vale">
            <Check aria-hidden="true" />
            Emitir vale
          </Button>
        </>
      }
    >
      <div className="c8-pilha">
        <p className="c8-mudo">O vale avulso é emitido para um cliente ou para qualquer pessoa e é usado como forma de pagamento na venda.</p>
        <Field como="div" label="Cliente" hint="Vazio = qualquer pessoa pode usar">
          {cliente ? (
            <CampoEscolhido nome={cliente.nome} campo="Cliente do vale" rotulo="Limpar cliente" onLimpar={() => setCliente(null)} />
          ) : (
            <BuscaSelect label="Cliente" placeholder="Digite para buscar (ou deixe vazio)" buscar={buscarClientesCadastro} recentes={RECENTES_CLIENTE} render={(p, q) => <Destaque texto={p.nome} q={q} />} onPick={(p) => setCliente({ id: p.id, nome: p.nome })} />
          )}
        </Field>
        <Field label="Valor" req error={erros.valor}>
          <Input className="num" inputMode="decimal" value={valor} onChange={(e) => setValor(e.target.value)} aria-label="Valor do vale" placeholder="0,00" />
        </Field>
        <Field label="Validade" error={erros.validade} hint={prazo > 0 ? `Vazio = ${prazo} dias (${dataBRd(somaDias(hojeISO(), prazo))})` : "Vazio = não vence"}>
          <Input type="date" min={hojeISO()} value={validade} onChange={(e) => setValidade(e.target.value)} aria-label="Validade do vale" />
        </Field>
        <Field label="Observação">
          <Input value={obs} onChange={(e) => setObs(e.target.value)} maxLength={200} aria-label="Observação do vale" />
        </Field>
      </div>
    </Folha>
  );
}

function VerValeFolha({ id, onClose, onProrrogar }: { id: string | null; onClose: () => void; onProrrogar?: (v: ValeCompra) => void }) {
  const d = useVerValeQuery(id);
  const v = d.data;
  return (
    <Folha aberta={Boolean(id)} onFechar={onClose} titulo={v ? `Vale ${v.codigo}` : "Vale-compra"}>
      {erroDoDetalhe(d) ? (
        <ErroCarregar q={d} oque="o vale-compra" />
      ) : d.isError && !v ? (
        <Empty title="Vale-compra não encontrado" />
      ) : !v ? (
        <Spinner />
      ) : (
        <div className="c8-pilha">
          <dl className="cel-cartao cel-dados">
            <div><dt>Cliente</dt><dd>{v.cliente_nome || "Qualquer pessoa"}</dd></div>
            <div><dt>Valor inicial</dt><dd>{brl(v.valor_inicial)}</dd></div>
            <div><dt>Saldo</dt><dd>{brl(v.saldo)}</dd></div>
            <div><dt>Situação</dt><dd data-tom={TOM_VALE[v.situacao]}>{SITUACAO_VALE[v.situacao]}</dd></div>
          </dl>
          <Field label="Validade" como="div">
            <div className="c8-linha-acoes">
              <Input value={v.validade ? dataBRd(v.validade) : "Não vence"} readOnly aria-label="Validade do vale" />
              {onProrrogar && valeProrrogavel(v) && (
                <Button type="button" className="cel-bt" onClick={() => onProrrogar(v)} data-testid="prorrogar-vale">
                  <CalendarPlus aria-hidden="true" />
                  Prorrogar
                </Button>
              )}
            </div>
          </Field>
          <div className="c8-linha-acoes">
            <BotoesComprovanteVale id={v.id} />
          </div>
          <Secao titulo="Histórico">
            <ul className="cel-cartao cel-lista">
              {v.movimentos.map((m) => (
                <li key={m.id} className="c8-item-cartao">
                  <div className="c8-item-topo">
                    <div className="c8-item-info">
                      <strong>{TIPO_MOV_VALE[m.tipo]}</strong>
                      <small>{fmtDataHora(m.criado_em)} · {m.pedido_numero ? `Venda nº ${m.pedido_numero}` : m.observacao || "—"}</small>
                    </div>
                    <div className="c8-item-fim">
                      <span className="c8-item-valor">{brl(m.valor)}</span>
                      <span className="cel-situacao">Saldo {brl(m.saldo_apos)}</span>
                    </div>
                  </div>
                </li>
              ))}
            </ul>
          </Secao>
        </div>
      )}
    </Folha>
  );
}

function ProrrogarValeFolha({ vale, onClose }: { vale: ValeCompra | null; onClose: () => void }) {
  const { data, setData, erro, salvando, minimo, salvar } = useProrrogarVale(vale, onClose);
  return (
    <Folha
      aberta={Boolean(vale)}
      onFechar={onClose}
      titulo={vale ? `Prorrogar vale ${vale.codigo}` : "Prorrogar vale"}
      rodape={
        <>
          <Button type="button" className="cel-bt alto" onClick={onClose}>Cancelar</Button>
          <Button type="button" className="cel-bt primary alto" carregando={salvando} disabled={salvando || !data} onClick={() => void salvar()} data-testid="confirmar-prorrogar">
            <Check aria-hidden="true" />
            Prorrogar
          </Button>
        </>
      }
    >
      {vale && (
        <div className="c8-pilha">
          <p className="c8-mudo">
            {vale.situacao === "vencido" ? `Vencido em ${dataBRd(vale.validade)}.` : `Válido até ${dataBRd(vale.validade)}; a nova data precisa ser posterior.`} O saldo de{" "}
            <b className="num">{brl(vale.saldo)}</b> continua o mesmo.
          </p>
          <Field label="Nova validade" req error={erro}>
            <Input type="date" min={minimo} value={data} onChange={(e) => setData(e.target.value)} aria-label="Nova validade do vale" />
          </Field>
        </div>
      )}
    </Folha>
  );
}
