// TROCA-LOJA-63: quais chamadas salvam o que está no formulário. As outras (de fundo, prévia, consulta, leitura, cotação, exportação
// ou envio de arquivo) não zeram o «há algo digitado», e a janela da loja não as chama de gravação.
const NAO_SALVA = /\/v1\/(notificacoes|eu|ia|auth)\/|previa|simula|calcular|conferir|consult|\/ler\b|ler-|transcrever|rascunho|anexos|fotos|arquivo|relatorios-personalizados\/(gerar|impressao)|\/(exportar|xmls)(\/|$)|\/compras\/xml$|\/(danfes|danfse)\/pdf$|\/(cotar|sugerir-ordem|pre-checagem|testar|explicar|diagnostico-locais|disponibilidade-svc)$/;

export const salvaOFormulario = (caminho: string) => !NAO_SALVA.test(caminho);
