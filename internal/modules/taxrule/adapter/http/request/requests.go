// Package request são os corpos HTTP aceitos pelo módulo. Números chegam como string
// ("18.00") ou número JSON e nunca passam por float (decimal.Fixed lê o texto).
package request

import "github.com/alfredokang/app-notalivre-backend/pkg/decimal"

// ProfileRequest é o PUT /v1/admin/tax-profiles/{code}.
type ProfileRequest struct {
	Name  string `json:"name"`
	Rules Rules  `json:"rules"`
}

// Rules é a regra fiscal.
type Rules struct {
	CFOPInternal           string  `json:"cfop_internal"`
	CFOPInterstate         string  `json:"cfop_interstate"`
	ICMS                   ICMS    `json:"icms"`
	PIS                    PIS     `json:"pis"`
	COFINS                 PIS     `json:"cofins"`
	IPI                    *IPI    `json:"ipi"`
	IBSCBS                 *IBSCBS `json:"ibs_cbs"`
	IS                     *IS     `json:"is"`
	ExcludeICMSFromPISBase bool    `json:"exclude_icms_from_pis_base"`
}

// ICMS é a regra do ICMS: CST (2 dígitos) no regime normal, CSOSN (3) no Simples.
type ICMS struct {
	Code              string        `json:"code"`
	Rate              decimal.Fixed `json:"rate"`
	BaseReduction     decimal.Fixed `json:"base_reduction"`
	FCPRate           decimal.Fixed `json:"fcp_rate"`
	SimplesCreditRate decimal.Fixed `json:"simples_credit_rate"`
	// SpecificRate é a alíquota ad rem do ICMS monofásico (CST 02 e 61), em R$ por unidade.
	SpecificRate decimal.Fixed `json:"specific_rate"`
}

// PIS é a regra do PIS ou da COFINS.
type PIS struct {
	CST  string        `json:"cst"`
	Rate decimal.Fixed `json:"rate"`
}

// IPI é a regra do IPI.
type IPI struct {
	CST       string        `json:"cst"`
	Rate      decimal.Fixed `json:"rate"`
	LegalCode string        `json:"legal_code"`
}

// IBSCBS é a regra do IBS/CBS. As alíquotas não vêm aqui: vêm da tabela por vigência.
type IBSCBS struct {
	CST            string          `json:"cst"`
	ClassTrib      string          `json:"class_trib"`
	RateReduction  decimal.Fixed   `json:"rate_reduction"`
	DeferralRate   decimal.Fixed   `json:"deferral_rate"`
	NoTax          bool            `json:"no_tax"`
	Monophasic     *Monophasic     `json:"monophasic"`
	PresumedCredit *PresumedCredit `json:"presumed_credit"`
}

// Monophasic é o IBS/CBS monofásico do combustível (CST 620), ad rem em R$ por unidade.
type Monophasic struct {
	IBSRate          decimal.Fixed `json:"ibs_rate"`
	CBSRate          decimal.Fixed `json:"cbs_rate"`
	RetentionIBSRate decimal.Fixed `json:"retention_ibs_rate"`
	RetentionCBSRate decimal.Fixed `json:"retention_cbs_rate"`
	ChargedBefore    bool          `json:"charged_before"`
}

// PresumedCredit é o crédito presumido da operação (cCredPres).
type PresumedCredit struct {
	Code       string        `json:"code"`
	IBSRate    decimal.Fixed `json:"ibs_rate"`
	CBSRate    decimal.Fixed `json:"cbs_rate"`
	Suspensive bool          `json:"suspensive"`
}

// IS é a regra do Imposto Seletivo do produto: ad valorem (rate, em %) e, quando a lei
// fixa, específica (specific_rate em R$ por unit).
type IS struct {
	CST          string        `json:"cst"`
	ClassTrib    string        `json:"class_trib"`
	Rate         decimal.Fixed `json:"rate"`
	SpecificRate decimal.Fixed `json:"specific_rate"`
	Unit         string        `json:"unit,omitempty"`
	NoTax        bool          `json:"no_tax"`
}

// PhaseRequest é o POST /v1/admin/tax-phases.
type PhaseRequest struct {
	ValidFrom        string        `json:"valid_from"` // AAAA-MM-DD
	ValidTo          string        `json:"valid_to"`
	ICMSReduction    decimal.Fixed `json:"icms_reduction"`
	PISCOFINSExtinct bool          `json:"pis_cofins_extinct"`
	SelectiveTax     bool          `json:"selective_tax"`
	Source           string        `json:"source"`
}

// RateRequest é o POST /v1/admin/tax-rates.
type RateRequest struct {
	Kind      string        `json:"kind"` // cbs, ibs_uf, ibs_mun
	UF        string        `json:"uf"`
	CityCode  string        `json:"city_code"`
	Value     decimal.Fixed `json:"value"`
	ValidFrom string        `json:"valid_from"` // AAAA-MM-DD
	ValidTo   string        `json:"valid_to"`
	Source    string        `json:"source"`
}

// SimulateRequest é o POST /v1/admin/tax/simulate.
type SimulateRequest struct {
	Date       string         `json:"date"` // vazio = hoje
	UF         string         `json:"uf"`
	CityCode   string         `json:"city_code"`
	Interstate bool           `json:"interstate"`
	Items      []SimulateItem `json:"items"`
}

// SimulateItem é um item a simular.
type SimulateItem struct {
	Profile   string        `json:"profile"`
	Origin    int           `json:"origin"`
	Quantity  decimal.Fixed `json:"quantity"`
	UnitPrice decimal.Fixed `json:"unit_price"`
	Discount  decimal.Fixed `json:"discount"`
	Freight   decimal.Fixed `json:"freight"`
	Insurance decimal.Fixed `json:"insurance"`
	Other     decimal.Fixed `json:"other"`
	// SelectiveQuantity é a quantidade na unidade do IS (qTrib); vazio = quantity.
	SelectiveQuantity decimal.Fixed `json:"selective_quantity"`
	// MonophasicQuantity é a quantidade do combustível na unidade da alíquota ad rem.
	MonophasicQuantity decimal.Fixed `json:"monophasic_quantity"`
}
