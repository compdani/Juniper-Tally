package payroll

// These mappings mirror App\Services\Reporting\Cra\T4OtherInformation.
var t4AmountBoxes = map[string]struct {
	tag     string
	maximum int64
}{
	"20": {"rpp_cntrb_amt", 10000000},
	"44": {"unn_dues_amt", 1000000000},
	"46": {"chrty_dons_amt", 1000000000},
	"52": {"padj_amt", 10000000},
}

var t4OtherInformation = map[string]struct {
	tag                 string
	firstYear, lastYear int
}{
	"30": {"hm_brd_lodg_amt", 0, 0},
	"31": {"spcl_wrk_site_amt", 0, 0},
	"32": {"prscb_zn_trvl_amt", 0, 0},
	"33": {"med_trvl_amt", 0, 0},
	"34": {"prsnl_vhcl_amt", 0, 0},
	"35": {"rsn_per_km_amt", 0, 2000},
	"36": {"low_int_loan_amt", 0, 0},
	"37": {"empe_hm_loan_amt", 0, 0},
	"38": {"sob_a00_feb_amt", 0, 0},
	"39": {"sod_d_a00_feb_amt", 0, 0},
	"40": {"oth_tx_ben_amt", 0, 0},
	"41": {"sod_d1_a00_feb_amt", 0, 0},
	"42": {"empt_cmsn_amt", 0, 0},
	"43": {"cfppa_amt", 0, 0},
	"53": {"dfr_sob_amt", 0, 0},
	"57": {"empt_inc_amt_covid_prd1", 2020, 2020},
	"58": {"empt_inc_amt_covid_prd2", 2020, 2020},
	"59": {"empt_inc_amt_covid_prd3", 2020, 2020},
	"60": {"empt_inc_amt_covid_prd4", 2020, 2020},
	"66": {"elg_rtir_amt", 0, 0},
	"67": {"nelg_rtir_amt", 0, 0},
	"69": {"indn_nelg_rtir_amt", 0, 0},
	"71": {"indn_empe_amt", 0, 0},
	"72": {"oc_incamt", 0, 0},
	"74": {"pr_90_cntrbr_amt", 0, 0},
	"75": {"pr_90_ncntrbr_amt", 0, 0},
	"77": {"cmpn_rpay_empr_amt", 0, 0},
	"78": {"fish_gro_ern_amt", 0, 0},
	"79": {"fish_net_ptnr_amt", 0, 0},
	"80": {"fish_shr_prsn_amt", 0, 0},
	"81": {"plcmt_emp_agcy_amt", 0, 0},
	"82": {"drvr_taxis_oth_amt", 0, 0},
	"83": {"brbr_hrdrssr_amt", 0, 0},
	"84": {"pub_trnst_pass_amt", 0, 0},
	"85": {"epaid_hlth_pln_amt", 0, 0},
	"86": {"stok_opt_csh_out_eamt", 0, 0},
	"87": {"vlntr_emergencyworker_xmpt_amt", 2011, 0},
	"88": {"indn_txmpt_sei_amt", 0, 0},
	"91": {"sod_d_after_jun2024_amt", 0, 0},
	"92": {"sod_d1_after_jun2024_amt", 0, 0},
	"94": {"indn_xmpt_rpp_amt", 0, 0},
	"95": {"indn_xmpt_unn_amt", 0, 0},
	"96": {"elg_prsnl_spprt_wrkr_inc_amt", 2026, 2030},
	"97": {"stok_opt_ben_amt", 0, 2000},
	"98": {"shr_opt_d_ben_amt", 0, 2000},
	"99": {"shr_opt_d1_ben_amt", 0, 2000},
}
