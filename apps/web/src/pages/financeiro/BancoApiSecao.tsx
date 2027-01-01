import { msgErroSimples } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useVoltarParaCa } from "../integracoes/ConectarNaCentral";
import { useState } from "react";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { api, useCan } from "../../lib/session";
import { Field, Input, Select, Spinner, useConfirm, useToast } from "../../ui/ui";
import { SenhaInput } from "../../ui/SenhaInput";
import { ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { errosDe } from "./comum";
import { fmtData, fmtDataHoraSeg } from "../../lib/datas";
import { digits, plural } from "../../lib/format";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";

// F-20 e F-21: «Conectar pela API do banco» (Inter, Itaú, C6, Banco do Brasil, Sicoob ou Bradesco) dentro do cadastro da conta bancária. As credenciais só vão ao servidor
// (cifradas lá) e nunca voltam: a tela mostra a impressão digital, a validade e os últimos 4 do client_id.

type Conexao = Schemas["BancoAPIConexao"];

const ESTADO_AVISO: Record<string, string> = {
  registrado: "Registrado no banco",
  nao_registrado: "Ainda não registrado",
  erro: "Falha ao registrar",
  indisponivel: "Indisponível (a API não tem endereço público https)",
};

type CodigoBanco = "077" | "341" | "336" | "001" | "756" | "237" | "748";

/** O que muda de um banco para o outro na tela: nome, onde criar a integração e o que o banco faz. */
const BANCOS: Record<
  CodigoBanco,
  {
    nome: string;
    curto: string;
    portal: string;
    extrato: string;
    aviso: string;
    /** app da Central de integrações */
    central: string;
    /** o extrato é o da conta (não só os Pix recebidos) */
    extratoDaConta?: boolean;
    carteira?: boolean;
    /** convênio, variação e chave de aplicação (Banco do Brasil) */
    convenio?: boolean;
    /** número do cliente e modalidade da cobrança (Sicoob); client_secret opcional */
    cliente?: boolean;
    /** CNPJ do beneficiário e produto da cobrança (Bradesco): só boleto com Pix, conexão nasce desligada */
    beneficiario?: boolean;
    /** código do beneficiário e posto da cobrança (Sicredi): sem certificado, só boleto com Pix, conexão nasce desligada */
    posto?: boolean;
  }
> = {
  "077": {
    nome: "Banco Inter",
    curto: "Inter",
    portal: "Crie a integração no portal do Inter (Soluções para sua empresa › Nova integração) e envie aqui o client_id, o client_secret e os arquivos .crt e .key.",
    extrato: "Extrato para a conciliação",
    aviso: "Aviso de pagamentos",
    central: "inter",
    extratoDaConta: true,
  },
  "341": {
    nome: "Itaú",
    curto: "Itaú",
    portal: "Crie a integração no portal do Itaú (devportal.itau.com.br) com o certificado da empresa e envie aqui o client_id, o client_secret e os arquivos .crt e .key. O Itaú identifica o beneficiário pela agência e pela conta cadastradas acima e pela carteira de cobrança abaixo; a chave Pix da conta é obrigatória para o boleto com Pix.",
    extrato: "Pix recebidos para a conciliação",
    aviso: "Aviso de Pix (o boleto é conferido a cada 10 minutos)",
    carteira: true,
    central: "inter",
  },
  "336": {
    nome: "C6 Bank",
    curto: "C6",
    portal: "Solicite as credenciais no portal do C6 (developers.c6bank.com.br) e envie aqui o client_id, o client_secret e os arquivos .crt e .key do certificado (se o C6 entregou um arquivo compactado, extraia-o antes). O C6 só emite boleto pela API junto com o Pix.",
    extrato: "Pix recebidos para a conciliação",
    aviso: "Aviso de Pix (o boleto é conferido a cada 10 minutos)",
    central: "inter",
  },
  "001": {
    nome: "Banco do Brasil",
    curto: "Banco do Brasil",
    portal: "Crie a aplicação no portal do desenvolvedor do BB (developers.bb.com.br) e envie aqui o client_id, o client_secret, a chave de aplicação (gw-dev-app-key) e o certificado (.crt e .key), exigido pelo Pix. O convênio, a carteira e a variação da carteira são os do seu contrato de cobrança com o BB; a chave Pix da conta é obrigatória para o Pix.",
    extrato: "Pix recebidos para a conciliação",
    aviso: "Aviso de Pix (o boleto é conferido a cada 10 minutos)",
    carteira: true,
    convenio: true,
    central: "bb",
  },
  "756": {
    nome: "Sicoob",
    curto: "Sicoob",
    portal: "Crie a aplicação no portal do desenvolvedor do Sicoob (developers.sicoob.com.br), habilite as APIs de cobrança, Pix e conta corrente e envie aqui o client_id e o certificado da integração (.crt e .key, ou .pfx); o client_secret só é necessário se o portal forneceu um (no ambiente de testes, cole o token de acesso do portal nesse campo). O número do cliente e a modalidade são os do seu contrato de cobrança; a cooperativa e a conta são as da conta bancária acima (Agência = cooperativa); a chave Pix da conta é obrigatória para o Pix.",
    extrato: "Extrato da conta para a conciliação",
    aviso: "Aviso de Pix (o boleto é conferido a cada 10 minutos)",
    central: "sicoob",
    extratoDaConta: true,
    carteira: true,
    cliente: true,
  },
  "237": {
    nome: "Bradesco",
    curto: "Bradesco",
    portal: "Crie a aplicação no portal de APIs do Bradesco (developers.bradesco.com.br), habilite a API de cobrança registrada com QR code e envie aqui o client_id, o client_secret e o certificado da integração (.crt e .key, ou .pfx). A API só funciona com contrato de cobrança com QR code: por isso a conexão é criada desativada.",
    extrato: "Extrato (indisponível no Bradesco)",
    aviso: "Aviso de pagamentos (o boleto é conferido a cada 10 minutos)",
    central: "bradesco",
    carteira: true,
    beneficiario: true,
  },
  "748": {
    nome: "Sicredi",
    curto: "Sicredi",
    portal: "Solicite a chave da aplicação (x-api-key) no portal do desenvolvedor do Sicredi (developers.sicredi.com.br; liberada por chamado de suporte) e gere o código de acesso no Internet Banking (Cobrança › Código de Acesso). A API não usa certificado. O código do beneficiário e o posto são os do seu contrato de cobrança na modalidade API; a cooperativa é a agência da conta bancária. O boleto com Pix exige a modalidade híbrida habilitada: por isso a conexão é criada desativada.",
    extrato: "Extrato (indisponível no Sicredi)",
    aviso: "Aviso de pagamentos (o boleto é conferido a cada 10 minutos)",
    central: "sicredi",
    carteira: true,
    posto: true,
  },
};

const codigoPorNome = (nome?: string): CodigoBanco => {
  const n = (nome ?? "").toLowerCase();
  if (n.includes("ita")) return "341";
  if (n.includes("c6")) return "336";
  if (n.includes("brasil") || n === "bb") return "001";
  if (n.includes("sicoob") || n.includes("bancoob")) return "756";
  if (n.includes("bradesco")) return "237";
  if (n.includes("sicredi")) return "748";
  return "077";
};

// o servidor aceita até 100 000 caracteres em base64 (≈ 75 KB de arquivo)
const TAMANHO_MAX_PFX = 75_000;

const lerBase64 = async (f: File | undefined) => {
  if (!f) return "";
  const bytes = new Uint8Array(await f.arrayBuffer());
  let bin = "";
  for (const b of bytes) bin += String.fromCharCode(b);
  return btoa(bin);
};

const lerArquivo = (f: File | undefined) => (f ? f.text() : Promise.resolve(""));

export function BancoApiSecao({ contaId, bancoNome }: { contaId: string; bancoNome?: string }) {
  const can = useCan();
  const voltarPara = useVoltarParaCa();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const editavel = can("financeiro.bancos.api.configurar");
  const chave = ["fin-banco-api", contaId];
  const con = useQuery({ queryKey: chave, queryFn: () => api.call(api.client.GET("/financeiro/contas-bancarias/{id}/api", { params: { path: { id: contaId } } })) });
  const eventos = useQuery({
    queryKey: [...chave, "eventos"],
    enabled: !!con.data?.conectada,
    queryFn: () => api.call(api.client.GET("/financeiro/contas-bancarias/{id}/api/eventos", { params: { path: { id: contaId } } })),
  });
  const chaveTela = `fin-banco-api:${contaId}`;
  const [escolhido, setEscolhido] = useEstadoDaTela<CodigoBanco | null>(`${chaveTela}:banco`, null);
  const [carteira, setCarteira] = useEstadoDaTela<string | null>(`${chaveTela}:carteira`, null);
  const [convenio, setConvenio] = useEstadoDaTela<string | null>(`${chaveTela}:convenio`, null);
  const [variacao, setVariacao] = useEstadoDaTela<string | null>(`${chaveTela}:variacao`, null);
  const [appKey, setAppKey] = useState("");
  const [ambiente, setAmbiente] = useEstadoDaTela<"sandbox" | "producao" | null>(`${chaveTela}:ambiente`, null);
  const [clientId, setClientId] = useEstadoDaTela(`${chaveTela}:clientId`, "");
  // segredos e certificados ficam locais (nunca persistidos em estado compartilhado nem armazenados após envio)
  const [segredo, setSegredo] = useState("");
  const [cert, setCert] = useState("");
  const [privada, setPrivada] = useState("");
  const [pfx, setPfx] = useState("");
  const [senhaPfx, setSenhaPfx] = useState("");
  const [usos, setUsos] = useEstadoDaTela<{ cobranca?: boolean; pix?: boolean; extrato?: boolean; ativo?: boolean }>(`${chaveTela}:usos`, {});
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>(`${chaveTela}:erros`, {});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const [ocupadoNome, setOcupadoNome] = useState("");
  const { executar: rodarTrava, ocupado: emTrava } = useAcaoUnicaDaTela(chaveTela, async (nome: string, fn: () => Promise<void>) => {
    setOcupadoNome(nome);
    setErros({});
    try {
      await fn();
    } catch (e) {
      const campos = errosDe(e);
      const m = campos._ ?? msgErroSimples(e);
      setErros(campos._ ? { _: m } : { ...campos, _: m });
      if (!campos._) irParaErro();
      toast(m, "erro");
    } finally {
      setOcupadoNome("");
    }
  });
  const ocupado = emTrava ? ocupadoNome || "acao" : "";
  // sem isto a falha deixava o Spinner girando para sempre (TD-ERRO-LISTAS-d)
  if (!con.data && estadoDaLista(con, false) === "erro") return <ErroCarregar q={con} oque="a conexão com o banco" />;
  if (con.isLoading || !con.data) return <Spinner />;
  const c: Conexao = con.data;
  const codigo: CodigoBanco = c.conectada && c.banco in BANCOS ? (c.banco as CodigoBanco) : (escolhido ?? codigoPorNome(bancoNome));
  const bk = BANCOS[codigo];
  // no Banco do Brasil e no Sicoob o Pix e o extrato começam desligados (pedem escopos próprios na aplicação do portal)
  // Bradesco e Sicredi: só boleto com Pix (sem Pix avulso, extrato nem aviso de Pix)
  const soBoletoPix = !!(bk.beneficiario || bk.posto);
  const padraoUso = (atual: boolean) => (!c.conectada && (bk.convenio || bk.cliente || soBoletoPix) ? false : atual);
  // no Bradesco e no Sicredi a conexão nasce desligada até a pessoa conferir o contrato de cobrança com o banco
  const padraoAtivo = !c.conectada && soBoletoPix ? false : c.ativo;
  const atualizar = (nova: Conexao) => qc.setQueryData(chave, nova);
  const rodar = (nome: string, fn: () => Promise<void>) => rodarTrava(nome, fn);
  const salvar = () =>
    rodar("salvar", async () => {
      const novo = await api.call(
        api.client.PUT("/financeiro/contas-bancarias/{id}/api", {
          params: { path: { id: contaId } },
          body: {
            banco: codigo,
            carteira: bk.carteira ? carteira || undefined : undefined,
            convenio: bk.convenio || bk.cliente || soBoletoPix ? convenio || undefined : undefined,
            variacao: bk.convenio ? variacao || undefined : undefined,
            app_key: bk.convenio ? appKey || undefined : undefined,
            ambiente: ambiente ?? ((c.ambiente || "sandbox") as "sandbox" | "producao"),
            client_id: clientId || undefined,
            client_secret: segredo || undefined,
            certificado_pem: cert || undefined,
            chave_pem: privada || undefined,
            certificado_pfx: pfx || undefined,
            senha_pfx: pfx ? senhaPfx || undefined : undefined,
            usa_cobranca: usos.cobranca ?? c.usa_cobranca,
            usa_pix: soBoletoPix ? false : (usos.pix ?? padraoUso(c.usa_pix)),
            usa_extrato: soBoletoPix ? false : (usos.extrato ?? padraoUso(c.usa_extrato)),
            ativo: usos.ativo ?? padraoAtivo,
          },
        }),
      );
      setClientId("");
      setSegredo("");
      setCert("");
      setPrivada("");
      setPfx("");
      setSenhaPfx("");
      setCarteira(null);
      setConvenio(null);
      setVariacao(null);
      setAppKey("");
      setUsos({});
      setAmbiente(null);
      atualizar(novo);
      toast("Conexão salva. Agora teste a conexão.");
    });
  const testar = () => rodar("testar", async () => {
    const novo = await api.call(api.client.POST("/financeiro/contas-bancarias/{id}/api/testar", { params: { path: { id: contaId } } }));
    atualizar(novo);
    toast(novo.teste_ok ? "Conexão funcionando" : novo.teste_erro || "O banco recusou a conexão", novo.teste_ok ? undefined : "erro");
  });
  const registrar = () => rodar("webhook", async () => {
    atualizar(await api.call(api.client.POST("/financeiro/contas-bancarias/{id}/api/webhook", { params: { path: { id: contaId } }, body: {} })));
    toast("Aviso de pagamentos registrado no banco");
  });
  const extrato = () => rodar("extrato", async () => {
    const r = await api.call(api.client.POST("/financeiro/contas-bancarias/{id}/api/extrato", { params: { path: { id: contaId } }, body: {} }));
    qc.invalidateQueries({ queryKey: chave });
    qc.invalidateQueries({ queryKey: ["fin-extratos"] });
    toast(r.novas ? `${r.novas} ${plural(r.novas, "lançamento novo", "lançamentos novos")} no extrato` : "Nenhum lançamento novo");
  });
  const remover = async () => {
    if (!(await confirm("Desconectar esta conta do banco?", "As credenciais armazenadas são excluídas. Boletos em aberto precisam estar cancelados ou pagos.", "Desconectar", true, "Cancelar", true))) return;
    await rodar("remover", async () => {
      await api.call(api.client.DELETE("/financeiro/contas-bancarias/{id}/api", { params: { path: { id: contaId } } }));
      qc.invalidateQueries({ queryKey: chave });
      toast("Conta desconectada");
    });
  };
  const dtf = (v?: string | null) => (v ? fmtDataHoraSeg(v) : "nunca");
  return (
    <section className="banco-api" data-testid="banco-api" aria-label={`Conectar pela API do ${bk.curto}`}>
      <h3 style={{ margin: "16px 0 6px", fontSize: 13.5 }}>Conectar pela API do {bk.curto}</h3>
      <p className="muted" style={{ fontSize: 12.5, margin: "0 0 8px" }}>
        Emite boleto com Pix, cobra por Pix com QR dinâmico, efetua a baixa automática e importa {bk.extratoDaConta ? "o extrato" : "os Pix recebidos"} para a conciliação. {bk.portal}
      </p>
      {can("integracoes.ver") && (
        <p style={{ fontSize: 12.5, margin: "0 0 8px" }}>
          <Link to="/configuracoes/integracoes" search={{ app: bk.central, voltar: voltarPara } as never} data-testid="banco-api-central">Ver na Central de integrações</Link>
        </p>
      )}
      {c.simulado && <div className="note">Ambiente de desenvolvimento: nenhuma chamada real ao banco é feita.</div>}
      {!c.cifra_disponivel && <div className="note warn">A chave de criptografia do servidor não está configurada: não é possível armazenar credenciais.</div>}
      {erros._ && <div className="note warn" role="alert">{erros._}</div>}
      {c.conectada && (
        <dl className="banco-api-status" data-testid="banco-api-status">
          <div><dt>Situação</dt><dd>{c.ativo ? (c.teste_ok === true ? "Conectada" : c.teste_ok === false ? "Teste falhou" : "Salva, ainda não testada") : "Desativada"}</dd></div>
          <div><dt>Ambiente</dt><dd>{c.ambiente === "producao" ? "Produção" : "Sandbox (testes)"}</dd></div>
          <div><dt>{bk.posto ? "Chave da aplicação" : "Client ID"}</dt><dd>…{c.client_id_final}</dd></div>
          {!bk.posto && <div><dt>Certificado</dt><dd>{c.certificado_assunto}{c.certificado_validade ? ` · vence em ${fmtData(c.certificado_validade)}${c.certificado_vencido ? " (vencido)" : c.certificado_dias <= 30 ? ` (${c.certificado_dias} ${plural(c.certificado_dias, "dia", "dias")})` : ""}` : ""}</dd></div>}
          {!bk.posto && <div><dt>Impressão digital</dt><dd className="mono" style={{ wordBreak: "break-all" }}>{c.certificado_impressao.slice(0, 23)}…</dd></div>}
          <div><dt>{bk.aviso}</dt><dd data-testid="banco-api-webhook">{ESTADO_AVISO[c.webhook]}{c.webhook_erro ? `: ${c.webhook_erro}` : ""}</dd></div>
          <div><dt>Último teste</dt><dd>{dtf(c.teste_em)}{c.teste_erro ? ` · ${c.teste_erro}` : ""}</dd></div>
          <div><dt>Último extrato</dt><dd>{dtf(c.extrato_sync_em)}{c.extrato_erro ? ` · ${c.extrato_erro}` : ""}</dd></div>
        </dl>
      )}
      {editavel && (
        <>
          {codigo !== "077" && (
            <div className="note warn" role="note" data-testid="banco-api-nao-homologado">
              Não homologado: a integração com o {BANCOS[codigo].curto} ainda não foi conferida com o banco de verdade. Confira no ambiente de testes (sandbox) do banco antes de usar em produção.
            </div>
          )}
          <div className="fgrid g4">
            <Field label="Banco" hint={c.conectada ? "Para alterar o banco, desconecte a conta" : undefined}>
              <Select value={codigo} onChange={(e) => setEscolhido(e.target.value as CodigoBanco)} disabled={c.conectada} options={(Object.keys(BANCOS) as CodigoBanco[]).map((k) => ({ value: k, label: BANCOS[k].nome }))} data-testid="banco-api-banco" />
            </Field>
            <Field label="Ambiente">
              <Select value={ambiente ?? c.ambiente ?? "sandbox"} onChange={(e) => setAmbiente(e.target.value as "sandbox" | "producao")} options={[{ value: "sandbox", label: "Sandbox (testes)" }, { value: "producao", label: "Produção" }]} data-testid="banco-api-ambiente" />
            </Field>
            <Field label={bk.posto ? "Chave da aplicação (x-api-key)" : "Client ID"} error={erros.client_id} hint={c.conectada ? "Vazio mantém o valor salvo" : undefined}>
              <Input value={clientId} onChange={(e) => setClientId(e.target.value)} autoComplete="off" data-testid="banco-api-client-id" />
            </Field>
            <Field label={bk.cliente ? "Client secret (opcional)" : bk.posto ? "Código de acesso" : "Client secret"} error={erros.client_secret} hint={c.conectada ? "Vazio mantém o valor salvo" : undefined}>
              <Input type="password" value={segredo} onChange={(e) => setSegredo(e.target.value)} autoComplete="new-password" data-testid="banco-api-client-secret" />
            </Field>
            {bk.convenio && (
              <>
                <Field label="Convênio de cobrança" req error={erros.convenio} hint="7 dígitos, do contrato de cobrança">
                  <Input value={convenio ?? c.convenio ?? ""} onChange={(e) => setConvenio(digits(e.target.value, 7))} inputMode="numeric" data-testid="banco-api-convenio" />
                </Field>
                <Field label="Variação da carteira" req error={erros.variacao} hint="Por exemplo 35">
                  <Input value={variacao ?? c.variacao ?? ""} onChange={(e) => setVariacao(digits(e.target.value, 3))} inputMode="numeric" data-testid="banco-api-variacao" />
                </Field>
                <Field label="Chave de aplicação (gw-dev-app-key)" req error={erros.app_key} hint={c.conectada && c.app_key_definida ? "Vazio mantém o valor salvo" : undefined}>
                  <Input type="password" value={appKey} onChange={(e) => setAppKey(e.target.value)} autoComplete="new-password" data-testid="banco-api-app-key" />
                </Field>
              </>
            )}
            {bk.cliente && (
              <Field label="Número do cliente de cobrança" req error={erros.convenio} hint={c.conectada && c.agencia_conta ? `Cooperativa e conta: ${c.agencia_conta}` : "Até 9 dígitos, do contrato de cobrança"}>
                <Input value={convenio ?? c.convenio ?? ""} onChange={(e) => setConvenio(digits(e.target.value, 9))} inputMode="numeric" data-testid="banco-api-cliente" />
              </Field>
            )}
            {bk.beneficiario && (
              <Field label="CNPJ do beneficiário" req error={erros.convenio} hint={c.conectada && c.agencia_conta ? `Agência e conta: ${c.agencia_conta}` : "14 dígitos, o titular do contrato de cobrança; a agência e a conta (sem o dígito) vêm da conta bancária"}>
                <Input value={convenio ?? c.convenio ?? ""} onChange={(e) => setConvenio(digits(e.target.value, 14))} inputMode="numeric" data-testid="banco-api-beneficiario" />
              </Field>
            )}
            {bk.posto && (
              <Field label="Código do beneficiário" req error={erros.convenio} hint={c.conectada && c.agencia_conta ? `Cooperativa e conta: ${c.agencia_conta}` : "5 dígitos, dado pela cooperativa; a cooperativa e a conta vêm da conta bancária"}>
                <Input value={convenio ?? c.convenio ?? ""} onChange={(e) => setConvenio(digits(e.target.value, 5))} inputMode="numeric" data-testid="banco-api-beneficiario" />
              </Field>
            )}
            {bk.carteira && (
              <Field label={bk.posto ? "Posto da cobrança (carteira)" : bk.cliente ? "Modalidade da cobrança" : bk.beneficiario ? "Produto da cobrança (carteira)" : "Carteira de cobrança"} req={!bk.cliente} error={erros.carteira} hint={bk.posto ? "1 ou 2 dígitos, por exemplo 03" : bk.cliente ? "1 = simples com registro (vazio: 1)" : c.conectada && c.agencia_conta && !bk.convenio ? `Agência e conta: ${c.agencia_conta}` : bk.convenio ? "Por exemplo 17" : bk.beneficiario ? "Por exemplo 9" : "Por exemplo 109"}>
                <Input value={carteira ?? c.carteira ?? ""} onChange={(e) => setCarteira(digits(e.target.value, bk.posto ? 2 : 3))} inputMode="numeric" data-testid="banco-api-carteira" />
              </Field>
            )}
            {!bk.posto && (
              <>
            <Field label="Certificado (.crt)" error={erros.certificado_pem} errorId="banco-api-crt-erro">
              <input type="file" accept=".crt,.pem,.cer" onChange={async (e) => setCert(await lerArquivo(e.target.files?.[0]))} data-testid="banco-api-crt" aria-invalid={erros.certificado_pem ? true : undefined} aria-describedby={erros.certificado_pem ? "banco-api-crt-erro" : undefined} style={{ display: "block", maxWidth: "100%", fontSize: 16, minHeight: 44 }} />
            </Field>
            <Field label="Chave privada (.key)" error={erros.chave_pem} errorId="banco-api-key-erro">
              <input type="file" accept=".key,.pem" onChange={async (e) => setPrivada(await lerArquivo(e.target.files?.[0]))} data-testid="banco-api-key" aria-invalid={erros.chave_pem ? true : undefined} aria-describedby={erros.chave_pem ? "banco-api-key-erro" : undefined} style={{ display: "block", maxWidth: "100%", fontSize: 16, minHeight: 44 }} />
            </Field>
            <Field label="Ou um arquivo .pfx / .p12" error={erros.certificado_pfx} errorId="banco-api-pfx-erro" hint="Em vez do .crt e do .key; a senha não é armazenada">
              <input type="file" accept=".pfx,.p12" onChange={async (e) => {
                const f = e.target.files?.[0];
                if (f && f.size > TAMANHO_MAX_PFX) {
                  e.target.value = "";
                  setPfx("");
                  setErros({ certificado_pfx: "Arquivo grande demais para um certificado (limite de 75 KB)." });
                  return;
                }
                setErros({});
                setPfx(await lerBase64(f));
              }} data-testid="banco-api-pfx" aria-invalid={erros.certificado_pfx ? true : undefined} aria-describedby={erros.certificado_pfx ? "banco-api-pfx-erro" : undefined} style={{ display: "block", maxWidth: "100%", fontSize: 16, minHeight: 44 }} />
            </Field>
            {pfx && (
              <Field label="Senha do arquivo .pfx" error={erros.senha_pfx}>
                <SenhaInput value={senhaPfx} onChange={(e) => setSenhaPfx(e.target.value)} autoComplete="new-password" data-testid="banco-api-pfx-senha" />
              </Field>
            )}
              </>
            )}
          </div>
          <div className="toggles" style={{ margin: "6px 0" }}>
            {(
              [
                ["cobranca", "Boleto com Pix", c.usa_cobranca],
                ["pix", "Cobrança Pix (QR dinâmico)", padraoUso(c.usa_pix)],
                ["extrato", bk.extrato, padraoUso(c.usa_extrato)],
                ["ativo", "Conexão ativa", padraoAtivo],
              ] as const
            )
              .filter(([k]) => !(soBoletoPix && (k === "pix" || k === "extrato")))
              .map(([k, nome, atual]) => (
              <label key={k}>
                <input type="checkbox" checked={usos[k] ?? atual} onChange={(e) => setUsos({ ...usos, [k]: e.target.checked })} />
                {nome}
              </label>
            ))}
          </div>
          <div className="banco-api-acoes" style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            <button type="button" className="btn primary" onClick={salvar} disabled={!!ocupado || !c.cifra_disponivel} data-testid="banco-api-salvar">{ocupado === "salvar" ? "Salvando…" : c.conectada ? "Salvar alterações" : "Conectar"}</button>
            {c.conectada && (
              <>
                <button type="button" className="btn" onClick={testar} disabled={!!ocupado} data-testid="banco-api-testar">Testar conexão</button>
                {!soBoletoPix && <button type="button" className="btn" onClick={registrar} disabled={!!ocupado || c.webhook === "indisponivel"} data-testid="banco-api-webhook-registrar">Registrar aviso de pagamentos</button>}
                {c.usa_extrato && <button type="button" className="btn" onClick={extrato} disabled={!!ocupado} data-testid="banco-api-extrato">{bk.extratoDaConta ? "Buscar extrato agora" : "Buscar Pix recebidos agora"}</button>}
                <button type="button" className="btn danger" onClick={remover} disabled={!!ocupado}>Desconectar</button>
              </>
            )}
          </div>
        </>
      )}
      {(eventos.data ?? []).length > 0 && (
        <details style={{ marginTop: 10 }}>
          <summary>Avisos recentes do banco</summary>
          <ul className="muted" style={{ fontSize: 12.5 }}>
            {(eventos.data ?? []).slice(0, 8).map((ev) => (
              <li key={ev.id}>{fmtDataHoraSeg(ev.em)} · {ev.tipo === "pix" ? "Pix" : "Boleto"} · {ev.resultado.replace("_", " ")}{ev.mensagem ? ` · ${ev.mensagem}` : ""}</li>
            ))}
          </ul>
        </details>
      )}
      <ErroOpcoes q={eventos} oque="os avisos recentes do banco" />
      {node}
    </section>
  );
}
