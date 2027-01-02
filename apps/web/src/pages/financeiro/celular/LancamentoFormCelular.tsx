// Formulário de conta a pagar e a receber no celular (CEL-13A, desenho `nova-conta.webp`).
// Consome `useLancamentoForm` (mesmo estado em `EstadoDaTela`, idempotência, rascunho de IA, código de barras,
// parcelamento, rateio, orçamento e saída segura do computador), com leitor de boleto pelo `Leitor` compartilhado.
import { Camera } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useRef, useState } from "react";
import { brl, digits } from "../../../lib/format";
import { parseNum } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { api } from "../../../lib/session";
import { sinalDeLeitura } from "../../../lib/sinal-leitura";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista, SemConexao } from "../../../ui/celular/Estados";
import { Folha } from "../../../ui/celular/Folha";
import { Leitor } from "../../../ui/celular/Leitor";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, type AcaoTopo } from "../../../ui/celular/Topo";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Field, Input, Modal, Select, Switch } from "../../../ui/ui";
import { CamposExtrasInputs } from "../../estoque/comum";
import { ClassificacaoLinhas } from "../BaixaClassificacao";
import { CodigoBarrasCampo } from "../CodigoBarrasCampo";
import { EntidadeEscolhida, ENTIDADES, errosDe, OQUE, RECEBIDO, ROTA, type EntidadeTipo, type Tipo } from "../comum";
import { CAMPOS_MAIS_OPCOES, useLancamentoForm } from "../lancamento-form-regras";
import { RateioModal, ResumoRateio } from "../Rateio";
import "./financeiro-celular.css";

const TAMANHOS_BOLETO = [44, 47, 48];

export default function LancamentoFormCelular({ tipo, id }: { tipo: Tipo; id?: string }) {
  const nav = useNavigate();
  const [maisAberto, setMaisAberto] = useState(false);
  const [cameraAberta, setCameraAberta] = useState(false);
  const [msgLeitor, setMsgLeitor] = useState("");
  const pausadoRef = useRef(false);

  const vm = useLancamentoForm(tipo, id, (er) => {
    if (Object.keys(er).some((k) => CAMPOS_MAIS_OPCOES.has(k) || k.startsWith("campos_extras"))) {
      setMaisAberto(true);
    }
  });
  const saida = useSaidaSegura(vm.tocou);
  vm.registrarLiberarSaida(saida.liberar);
  const salvar = (motivoExcecao?: string) => vm.salvar(motivoExcecao, saida.liberar);

  const pagar = tipo === "pagar";
  const voltar = () => void nav({ to: ROTA[tipo] });
  const semRede = !!id && !vm.l && (vm.atual.isPaused || (vm.atual.isError && ehErroDeRede(vm.atual.error)));

  if (semRede) {
    return (
      <div className="fin-cel fin-cel-form">
        <Tela nome={`fin-${tipo}-form:${id}`} topo={<Topo titulo={`Editar ${vm.rotulo}`} aoVoltar={voltar} />}>
          <SemConexao detalhe="Os dados da conta aparecem quando a conexão voltar." />
          <Button type="button" className="cel-bt alto" onClick={() => void vm.atual.refetch()}>
            Tentar novamente
          </Button>
        </Tela>
      </div>
    );
  }
  if (id && (vm.atual.isLoading || (vm.l && !vm.versao))) {
    return (
      <div className="fin-cel fin-cel-form">
        <Tela nome={`fin-${tipo}-form:${id}`} topo={<Topo titulo={`Editar ${vm.rotulo}`} aoVoltar={voltar} />}>
          <EsqueletoLista />
        </Tela>
      </div>
    );
  }
  if (id && erroDoDetalhe(vm.atual)) {
    return (
      <div className="fin-cel fin-cel-form">
        <Tela nome={`fin-${tipo}-form:${id}`} topo={<Topo titulo={`Editar ${vm.rotulo}`} aoVoltar={voltar} />}>
          <ErroCarregar q={vm.atual} oque="o lançamento" />
        </Tela>
      </div>
    );
  }

  const maisDeUmaLoja = (vm.me.data?.lojas.length ?? 0) > 1;
  const abrirTrocaLoja = () => {
    document.querySelector<HTMLButtonElement>('.cs-topo button[data-testid="loja-atual"]')?.click();
  };

  const lerBoletoCamera = async (texto: string) => {
    const d = digits(texto);
    if (!TAMANHOS_BOLETO.includes(d.length)) {
      setMsgLeitor("Código fora do formato de boleto ou conta (44, 47 ou 48 dígitos).");
      sinalDeLeitura("erro", true);
      return;
    }
    pausadoRef.current = true;
    try {
      const r = await api.call(api.client.POST("/financeiro/contas-a-pagar/ler-codigo", { body: { codigo: texto, lancamento_id: id } }));
      sinalDeLeitura("ok", true);
      vm.preencherDoCodigo(r);
      setMsgLeitor("");
      setCameraAberta(false);
    } catch (e) {
      sinalDeLeitura("erro", true);
      setMsgLeitor(errosDe(e).codigo ?? errosDe(e)._ ?? "Não foi possível ler o código.");
    } finally {
      pausadoRef.current = false;
    }
  };

  const entLabel = ENTIDADES.find((x) => x.value === vm.f.entidadeTipo)?.label ?? "Pessoa";
  const topoAcoes: [AcaoTopo?] = [
    pagar ? { rotulo: "Ler boleto", icone: Camera, aoTocar: () => (setMsgLeitor(""), setCameraAberta(true)) } : undefined,
  ];
  const titulo = id ? `Editar ${vm.rotulo}` : pagar ? "Nova conta a pagar" : "Nova conta a receber";

  return (
    <div className="fin-cel fin-cel-form">
      {saida.node}
      {vm.gerenteNode}
      <Tela
        nome={`fin-${tipo}-form:${id ?? "novo"}`}
        testid="lancamento-form-celular"
        topo={
          <Topo
            titulo={titulo}
            subtitulo={maisDeUmaLoja ? vm.me.data?.loja_atual?.nome : undefined}
            aoTocarSubtitulo={maisDeUmaLoja ? abrirTrocaLoja : undefined}
            aoVoltar={voltar}
            acoes={topoAcoes}
          />
        }
        rodape={
          <RodapeTarefa
            resumo={{ rotulo: pagar ? "Total a pagar" : "Total a receber", valor: brl(vm.total) }}
            acao={{
              id: id ? "atualizar-conta" : vm.f.recorrente ? "salvar-recorrente" : "salvar-conta",
              rotulo: id ? "Salvar alterações" : vm.f.recorrente ? "Salvar recorrente" : "Salvar conta",
              aoTocar: () => salvar(),
              carregando: vm.salvando,
              rotuloCarregando: "Salvando…",
              testid: "salvar-lancamento",
            }}
          />
        }
      >
        <div className="fin-cel-form-corpo">
          <div className="fin-cel-valor-campo">
            <Field label="Valor (R$)" req error={vm.erros.valor}>
              <Input inputMode="decimal" value={vm.f.valor} onChange={(e) => vm.set("valor", e.target.value)} placeholder="0,00" data-testid="lanc-valor" />
            </Field>
          </div>

          <Field
            como="grupo"
            label={`Selecione ${vm.f.entidadeTipo === "funcionario" ? "um funcionário" : `um ${entLabel.toLowerCase()}`}`}
            error={vm.erros.pessoa_id ?? vm.erros.funcionario_id}
          >
            <div className="fin-cel-entidade-chip">
              <EntidadeEscolhida
                tipo={vm.f.entidadeTipo}
                escolhida={vm.f.entidade}
                onPick={(p) => vm.set("entidade", p)}
                onLimpar={() => vm.set("entidade", null)}
                rotulo="Alterar"
                espalhado
              />
            </div>
          </Field>

          <div className="fin-cel-par">
            <Field label={vm.f.parcelado ? "Vencimento da 1ª parcela" : "Vencimento"} req error={vm.erros.vencimento}>
              <Input type="date" value={vm.f.vencimento} onChange={(e) => vm.set("vencimento", e.target.value)} data-testid="lanc-vencimento" />
            </Field>
            {!id && !vm.f.recorrente && (
              <Field como="grupo" label="Parcelamento">
                <div className="fin-seg" role="group" aria-label="Parcelamento" style={{ width: "100%", minHeight: 48, alignItems: "center" }}>
                  <button type="button" style={{ flex: 1, minHeight: 44 }} aria-pressed={!vm.f.parcelado} onClick={() => vm.set("parcelado", false)}>
                    Único
                  </button>
                  <button
                    type="button"
                    style={{ flex: 1, minHeight: 44 }}
                    aria-pressed={vm.f.parcelado}
                    onClick={() => vm.set("parcelado", true)}
                    data-testid="parcelado"
                  >
                    Parcelado
                  </button>
                </div>
              </Field>
            )}
          </div>

          {vm.f.parcelado && !id && (
            <section className="cel-cartao fin-cel-cartao fin-parcelas">
              <div className="fin-cel-par">
                <Field label="Número de parcelas" error={vm.erros.parcelamento}>
                  <Input inputMode="numeric" value={vm.f.qtd} onChange={(e) => vm.set("qtd", e.target.value)} data-testid="parcelas-qtd" />
                </Field>
                <Field label="Intervalo (dias)">
                  <Input inputMode="numeric" value={vm.f.intervalo} onChange={(e) => vm.set("intervalo", e.target.value)} />
                </Field>
              </div>
              {vm.parcelas.map((p, i) => (
                <div key={i} className="fin-cel-parcela-it">
                  <strong>
                    Parcela {i + 1}/{vm.parcelas.length}
                  </strong>
                  <div className="fin-cel-par">
                    <Field label={`Vencimento da parcela ${i + 1}`}>
                      <Input
                        type="date"
                        value={p.vencimento}
                        onChange={(e) => vm.set("itens", vm.parcelas.map((x, j) => (j === i ? { ...x, vencimento: e.target.value } : x)))}
                        aria-label={`Vencimento da parcela ${i + 1}`}
                      />
                    </Field>
                    <Field label={`Valor da parcela ${i + 1}`}>
                      <Input
                        inputMode="decimal"
                        value={p.valor}
                        onChange={(e) => vm.set("itens", vm.parcelas.map((x, j) => (j === i ? { ...x, valor: e.target.value } : x)))}
                        aria-label={`Valor da parcela ${i + 1}`}
                      />
                    </Field>
                  </div>
                </div>
              ))}
              {Math.abs(vm.somaParcelas - vm.valor) > 0.004 && (
                <small className="fin-cel-erro">
                  As parcelas somam {brl(vm.somaParcelas)}, mas o valor é {brl(vm.valor)}.
                </small>
              )}
            </section>
          )}

          {vm.f.rateio.length === 0 ? (
            <Field label="Plano de contas" req error={vm.erros.plano_conta_id}>
              <SelectBusca
                value={vm.f.plano}
                onChange={(e) => vm.set("plano", e.target.value)}
                placeholder="Selecione"
                options={vm.planosDoTipo.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))}
                data-testid="lanc-plano"
              />
            </Field>
          ) : (
            <section className="cel-cartao fin-cel-cartao">
              <div className="fin-cel-rateio-cab">
                <strong>Rateio ({vm.f.rateio.length})</strong>
                <button type="button" className="btn" onClick={() => vm.setRateioAberto(true)} data-testid="ratear">
                  Editar rateio
                </button>
              </div>
              <ResumoRateio linhas={vm.f.rateio} valor={vm.valor} erro={vm.erros.rateio} rotulo="Rateio do lançamento" />
            </section>
          )}

          {vm.avisosOrc.map((a) => (
            <div key={`${a.orcamento_id}-${a.mes}`} className={`orc-faixa${a.acao === "parar" ? " para" : ""}`} role="status" data-testid="orc-faixa">
              <p>
                {a.mensagem}
                {a.acao === "parar"
                  ? vm.can("financeiro.orcamento.excecao")
                    ? " Para salvar, informe o motivo da exceção."
                    : " O orçamento está em «parar»: apenas quem tem a permissão de exceção pode salvar."
                  : ""}
              </p>
            </div>
          ))}

          <Field label={`Descrição do ${vm.rotulo}`} req error={vm.erros.descricao}>
            <Input value={vm.f.descricao} onChange={(e) => vm.set("descricao", e.target.value)} data-testid="lanc-descricao" />
          </Field>

          {pagar && (
            <CodigoBarrasCampo
              valor={vm.f.codigoBarras}
              onChange={(v) => vm.set("codigoBarras", v)}
              onLido={vm.preencherDoCodigo}
              erro={vm.erros.codigo_barras}
              lancamentoId={id}
            />
          )}

          <div className="fin-cel-par">
            <Field label={pagar ? "Forma de pagamento" : "Forma de recebimento"} req error={vm.erros.forma_pagamento_id}>
              <Select
                value={vm.f.forma}
                onChange={(e) => vm.escolherForma(e.target.value)}
                placeholder="Selecione"
                options={vm.formasTipo.map((x) => ({ value: x.id, label: x.nome }))}
                data-testid="lanc-forma"
              />
            </Field>
            <Field label="Conta bancária" req error={vm.erros.conta_bancaria_id}>
              <Select
                value={vm.f.conta}
                onChange={(e) => vm.set("conta", e.target.value)}
                placeholder="Selecione"
                options={vm.contasLoja.map((c) => ({ value: c.id, label: c.nome }))}
                data-testid="lanc-conta"
              />
            </Field>
          </div>

          {!id && !vm.f.parcelado && !vm.f.recorrente && (
            <div className="fin-cel-par">
              <Field
                label={`${RECEBIDO[tipo]}?`}
                hint={vm.forma?.confirmacao_automatica === "sempre" ? "Esta forma confirma automaticamente" : undefined}
                error={vm.erros.pago}
              >
                <Select
                  value={vm.f.pago}
                  onChange={(e) => vm.set("pago", e.target.value as typeof vm.f.pago)}
                  options={[
                    { value: "nao", label: "Não" },
                    { value: "sim", label: "Sim" },
                  ]}
                  placeholder={vm.forma?.confirmacao_automatica === "sempre" ? "Sim (automático)" : "Não"}
                  data-testid="lanc-pago"
                />
              </Field>
              {vm.f.pago === "sim" && (
                <Field label={`Data do ${RECEBIDO[tipo].toLowerCase()}`} req error={vm.erros.data_pagamento}>
                  <Input type="date" value={vm.f.dataPagamento} onChange={(e) => vm.set("dataPagamento", e.target.value)} />
                </Field>
              )}
            </div>
          )}

          {vm.vaiPagar && (
            <>
              <Field label="Tarifa bancária (R$)" hint="Debitada da conta além do valor; lançada na DRE como tarifa" error={vm.erros.baixa || vm.erros.tarifa}>
                <Input inputMode="decimal" value={vm.f.tarifa} onChange={(e) => vm.set("tarifa", e.target.value)} placeholder="0,00" data-testid="lanc-tarifa" />
              </Field>
              <ClassificacaoLinhas
                tipo={tipo}
                valores={{ juros: 0, desconto: 0, tarifa: parseNum(vm.f.tarifa) }}
                valor={vm.classif}
                onChange={vm.setClassif}
                erros={vm.erros}
                mostrar={["tarifa"]}
              />
            </>
          )}

          {!id && pagar && !vm.f.parcelado && (
            <div className="cel-cartao fin-cel-switch-cartao">
              <div>
                <p>Lançamento mensal recorrente</p>
                <small>Cria conta fixa mensal e já lança o primeiro vencimento</small>
              </div>
              <Switch
                checked={vm.f.recorrente}
                onChange={(v) => vm.set("recorrente", v)}
                label="Lançamento mensal recorrente"
              />
            </div>
          )}

          <Recolhivel
            classe="fin-recolhivel"
            titulo="Mais opções"
            aberta={maisAberto}
            aoAlternar={setMaisAberto}
            sempreMontada
          >
            <div className="fin-cel-form-corpo">
              <Field label="Data de competência" req error={vm.erros.competencia}>
                <Input type="date" value={vm.f.competencia} onChange={(e) => vm.set("competencia", e.target.value)} />
              </Field>

              <Field label="Outro tipo de cadastro">
                <Select
                  value={vm.f.entidadeTipo}
                  onChange={(e) => {
                    vm.set("entidadeTipo", e.target.value as EntidadeTipo);
                    vm.set("entidade", null);
                  }}
                  options={ENTIDADES}
                  aria-label={pagar ? "Não é um fornecedor?" : "Não é um cliente?"}
                />
              </Field>

              {vm.f.rateio.length === 0 && (
                <>
                  <Field label="Centro de custo" error={vm.erros.centro_custo_id}>
                    <Select
                      value={vm.f.centro}
                      onChange={(e) => vm.set("centro", e.target.value)}
                      placeholder="Nenhum"
                      options={(vm.centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))}
                    />
                  </Field>
                  <button type="button" className="btn cel-bt" onClick={() => vm.setRateioAberto(true)} data-testid="ratear">
                    Ratear por plano e centro de custo
                  </button>
                </>
              )}

              <div className="fin-cel-par">
                <Field label="Desconto (R$)" error={vm.erros.desconto}>
                  <Input inputMode="decimal" value={vm.f.desconto} onChange={(e) => vm.set("desconto", e.target.value)} placeholder="0,00" />
                </Field>
                <Field label="Juros (R$)" error={vm.erros.juros}>
                  <Input inputMode="decimal" value={vm.f.juros} onChange={(e) => vm.set("juros", e.target.value)} placeholder="0,00" />
                </Field>
              </div>

              <div className="fin-cel-par">
                <Field label="NF-e" error={vm.erros.nfe}>
                  <Input value={vm.f.nfe} onChange={(e) => vm.set("nfe", e.target.value)} />
                </Field>
                {!pagar && (
                  <Field label="NFS-e" error={vm.erros.nfse}>
                    <Input value={vm.f.nfse} onChange={(e) => vm.set("nfse", e.target.value)} />
                  </Field>
                )}
              </div>

              <Field label={`Observação sobre este ${vm.rotulo}`} error={vm.erros.observacao}>
                <Input value={vm.f.obs} onChange={(e) => vm.set("obs", e.target.value)} />
              </Field>

              <CamposExtrasInputs entidade="lancamento" valores={vm.f.extras} onChange={(v) => vm.set("extras", v)} erros={vm.erros} />
            </div>
          </Recolhivel>

          <ErroApoio
            consultas={[
              [vm.plano, OQUE.plano],
              [vm.centros, OQUE.centros],
              [vm.formas, OQUE.formas],
              [vm.contas, OQUE.contas],
            ]}
          />
        </div>

        <Folha aberta={cameraAberta} titulo="Ler boleto" onFechar={() => setCameraAberta(false)}>
          <Leitor
            dica="Aponte a câmera para o código de barras do boleto"
            pausado={pausadoRef}
            resultado={msgLeitor}
            aoLer={(codigo) => void lerBoletoCamera(codigo)}
          />
        </Folha>

        <Modal
          open={vm.motivo !== null}
          onClose={() => vm.setMotivo(null)}
          title="Orçamento estourado"
          footer={
            <>
              <button type="button" className="btn ghost" onClick={() => vm.setMotivo(null)}>
                Cancelar
              </button>
              <button
                type="button"
                className="btn primary"
                disabled={vm.salvando || !(vm.motivo ?? "").trim()}
                onClick={async () => {
                  const m = (vm.motivo ?? "").trim();
                  vm.setMotivo(null);
                  await salvar(m);
                }}
                data-testid="orc-excecao-salvar"
              >
                Salvar com exceção
              </button>
            </>
          }
        >
          <p>{vm.avisosOrc.find((a) => a.acao === "parar")?.mensagem ?? "Este lançamento excede o orçamento da categoria, que está em «parar»."}</p>
          <Field label="Motivo da exceção" req hint="É registrado na auditoria do lançamento.">
            <Input value={vm.motivo ?? ""} maxLength={300} onChange={(e) => vm.setMotivo(e.target.value)} data-testid="orc-excecao-motivo" />
          </Field>
        </Modal>

        {vm.rateioAberto && (
          <RateioModal
            tipo={tipo}
            valor={vm.valor}
            inicial={vm.f.rateio.length ? vm.f.rateio : [{ plano: vm.f.plano, centro: vm.f.centro, percentual: "100,00" }]}
            consulta={vm.tabelas}
            onClose={() => vm.setRateioAberto(false)}
            onSave={(r) => {
              vm.set("rateio", r);
              vm.setRateioAberto(false);
            }}
          />
        )}
      </Tela>
    </div>
  );
}
