/**
 * Scoped bilingual copy for the Bank Reconciliation staff workflow.
 *
 * Uses vue-i18n local scope with `inheritLocale: true` so it follows the
 * global LocaleSwitch automatically without editing shared en.ts / fr.ts.
 * Keys can also be merged directly into web/src/i18n/{en,fr}.ts when wiring
 * the route title into web/src/router/routes.ts.
 */
export const bankReconciliationMessages = {
  en: {
    reconcileTitle: 'Reconcile',
    reconcileBackToBanking: 'Back to banking',
    reconcileBackToList: 'Back to reconciliations',
    reconcileAccountLabel: 'Account',
    reconcileAccountTypeBank: 'Bank',
    reconcileAccountTypeCreditCard: 'Credit card',
    reconcileNoAccounts: 'No active bank or credit-card accounts are available to reconcile.',
    reconcileLastReconciled: 'Last reconciled on {date}',
    reconcileNoneCompleted: 'No completed reconciliations on this account yet.',
    reconcileForeignCurrencyNotice:
      'Amounts are in {currency}, the currency of this account and its statements.',
    reconcileMissingAmountNoticeSingle:
      '{count} transaction below has no {currency} amount recorded, so it counts as 0.00 here.',
    reconcileMissingAmountNoticePlural:
      '{count} transactions below have no {currency} amount recorded, so they count as 0.00 here.',
    reconcileMissingAmountTooltip:
      'No {currency} amount was recorded for this transaction, so it counts as 0.00 here. Its home value is {amount} {homeCurrency}.',
    reconcileLoading: 'Loading reconciliation…',
    reconcileNetworkError: 'Juniper Tally could not be reached. Try again.',
    reconcileUnexpectedError: 'Something went wrong. Try again.',

    reconcileActionBegin: 'Reconcile',
    reconcileActionUndoLast: 'Undo last reconciliation',
    reconcileActionUndoThis: 'Undo reconciliation',
    reconcileActionEditDetails: 'Edit details',
    reconcileActionLeave: 'Leave',
    reconcileActionCancelSession: 'Cancel reconciliation',
    reconcileActionNow: 'Reconcile now',
    reconcileActionContinue: 'Continue',
    reconcileActionSaveChanges: 'Save changes',
    reconcileActionClose: 'Cancel',
    reconcileActionMarkAll: 'Mark all',
    reconcileActionUnmarkAll: 'Unmark all',
    reconcileActionViewDetail: 'View',

    reconcileBeginHeading: 'Begin reconciliation',
    reconcileBeginIntro:
      'Enter the ending balance from your bank statement, plus any service charges or interest earned.',
    reconcileEditHeading: 'Edit reconciliation details',
    reconcileEditIntro:
      'Adjust the statement figures, service charge, or interest. Lines you have already marked are kept.',

    reconcileStatementDate: 'Statement date',
    reconcileBeginningBalance: 'Beginning balance',
    reconcileEndingBalance: 'Ending balance',
    reconcileClearedBalance: 'Cleared balance',
    reconcileDifference: 'Difference',
    reconcileServiceCharge: 'Service charge',
    reconcileInterestEarned: 'Interest earned',
    reconcileServiceChargeShort: 'Service charge',
    reconcileInterestShort: 'Interest',
    reconcileAmount: 'Amount',
    reconcileDate: 'Date',
    reconcileAccount: 'Account',
    reconcileAccountNone: '—',

    reconcileHistoryHeading: 'Reconciliation history',
    reconcileHistoryEmpty: 'No reconciliations yet for this account.',
    reconcileColStatementDate: 'Statement date',
    reconcileColBeginning: 'Beginning',
    reconcileColEnding: 'Ending',
    reconcileColServiceCharge: 'Service charge',
    reconcileColInterest: 'Interest',
    reconcileColCompleted: 'Completed',
    reconcileColActions: 'Actions',

    reconcileSessionStatement: 'Statement {date}',
    reconcileSessionEnding: 'Ending {amount}',
    reconcilePanePayments: 'Cheques and Payments',
    reconcilePaneDeposits: 'Deposits and Other Credits',
    reconcileColMark: 'Mark',
    reconcileColDate: 'Date',
    reconcileColEntry: 'Entry',
    reconcileColMemo: 'Memo',
    reconcileColPaymentMethod: 'Payment method',
    reconcileColAmount: 'Amount',
    reconcilePaymentMethodCheque: 'Cheque',
    reconcileMarkedTitle: 'Marked',
    reconcileClickToMark: 'Click to mark',
    reconcilePaneEmpty: 'Nothing to reconcile on this side.',
    reconcileDetailPaneEmpty: 'Nothing cleared on this side.',
    reconcileSubtotal: 'Subtotal',

    reconcilePaymentsMarked: 'Payments marked',
    reconcileDepositsMarked: 'Deposits marked',
    reconcileServiceAndInterest: 'Service charge / Interest',

    reconcileDetailHeading: 'Reconciliation #{id}',
    reconcileStatusCompleted: 'Completed',
    reconcileStatusInProgress: 'In progress',
    reconcileCompletedLabel: 'Completed',
    reconcileItemsCleared: 'Items cleared',
    reconcileItemsClearedSummary: '{deposits} deposits · {payments} payments',

    reconcileConfirmCancel:
      'Cancel this in-progress reconciliation? Any pre-posted service-charge or interest entries will be reversed.',
    reconcileConfirmUndo:
      'Undo the last completed reconciliation? This will un-clear its lines and reverse any service charge or interest entries.',
    reconcileConfirmYesCancel: 'Yes, cancel reconciliation',
    reconcileConfirmYesUndo: 'Yes, undo reconciliation',

    reconcileStartedToast: 'Reconciliation started.',
    reconcileDetailsUpdatedToast: 'Reconciliation details updated.',
    reconcileCompletedToast: 'Reconciliation complete.',
    reconcileCancelledToast: 'Reconciliation cancelled.',
    reconcileUndoneToast: 'Last reconciliation undone.',

    reconcileErrRequiredDate: 'Enter a valid statement date (YYYY-MM-DD).',
    reconcileErrInvalidEndingBalance: 'Enter a valid ending balance.',
    reconcileErrInvalidBeginningBalance: 'Enter a valid beginning balance.',
    reconcileErrInvalidServiceCharge: 'Enter a valid positive service charge amount.',
    reconcileErrServiceChargeAccount: 'Pick an account for the service charge.',
    reconcileErrServiceChargeDate: 'Enter a valid service charge date.',
    reconcileErrInvalidInterest: 'Enter a valid positive interest earned amount.',
    reconcileErrInterestAccount: 'Pick an account for interest earned.',
    reconcileErrInterestDate: 'Enter a valid interest earned date.',
  },
  fr: {
    reconcileTitle: 'Rapprocher',
    reconcileBackToBanking: 'Retour à la banque',
    reconcileBackToList: 'Retour aux rapprochements',
    reconcileAccountLabel: 'Compte',
    reconcileAccountTypeBank: 'Banque',
    reconcileAccountTypeCreditCard: 'Carte de crédit',
    reconcileNoAccounts: 'Aucun compte bancaire ou de carte de crédit actif n’est disponible à rapprocher.',
    reconcileLastReconciled: 'Dernier rapprochement le {date}',
    reconcileNoneCompleted: 'Aucun rapprochement terminé pour ce compte.',
    reconcileForeignCurrencyNotice:
      'Les montants sont en {currency}, la devise de ce compte et de ses relevés.',
    reconcileMissingAmountNoticeSingle:
      '{count} opération ci-dessous n’a aucun montant en {currency} enregistré; elle compte donc pour 0,00 ici.',
    reconcileMissingAmountNoticePlural:
      '{count} opérations ci-dessous n’ont aucun montant en {currency} enregistré; elles comptent donc pour 0,00 ici.',
    reconcileMissingAmountTooltip:
      'Aucun montant en {currency} n’a été enregistré pour cette opération; elle compte donc pour 0,00 ici. Sa valeur en devise de base est de {amount} {homeCurrency}.',
    reconcileLoading: 'Chargement du rapprochement…',
    reconcileNetworkError: 'Juniper Tally est injoignable. Réessayez.',
    reconcileUnexpectedError: 'Une erreur est survenue. Réessayez.',

    reconcileActionBegin: 'Rapprocher',
    reconcileActionUndoLast: 'Annuler le dernier rapprochement',
    reconcileActionUndoThis: 'Annuler le rapprochement',
    reconcileActionEditDetails: 'Modifier les détails',
    reconcileActionLeave: 'Quitter',
    reconcileActionCancelSession: 'Annuler le rapprochement',
    reconcileActionNow: 'Rapprocher maintenant',
    reconcileActionContinue: 'Continuer',
    reconcileActionSaveChanges: 'Enregistrer les modifications',
    reconcileActionClose: 'Annuler',
    reconcileActionMarkAll: 'Tout cocher',
    reconcileActionUnmarkAll: 'Tout décocher',
    reconcileActionViewDetail: 'Voir',

    reconcileBeginHeading: 'Commencer le rapprochement',
    reconcileBeginIntro:
      'Saisissez le solde de clôture de votre relevé bancaire, ainsi que les frais de service ou intérêts gagnés éventuels.',
    reconcileEditHeading: 'Modifier les détails du rapprochement',
    reconcileEditIntro:
      'Ajustez les montants du relevé, les frais de service ou les intérêts. Les lignes déjà cochées sont conservées.',

    reconcileStatementDate: 'Date du relevé',
    reconcileBeginningBalance: 'Solde d’ouverture',
    reconcileEndingBalance: 'Solde de clôture',
    reconcileClearedBalance: 'Solde rapproché',
    reconcileDifference: 'Écart',
    reconcileServiceCharge: 'Frais de service',
    reconcileInterestEarned: 'Intérêts gagnés',
    reconcileServiceChargeShort: 'Frais de service',
    reconcileInterestShort: 'Intérêts',
    reconcileAmount: 'Montant',
    reconcileDate: 'Date',
    reconcileAccount: 'Compte',
    reconcileAccountNone: '—',

    reconcileHistoryHeading: 'Historique des rapprochements',
    reconcileHistoryEmpty: 'Aucun rapprochement pour ce compte pour l’instant.',
    reconcileColStatementDate: 'Date du relevé',
    reconcileColBeginning: 'Ouverture',
    reconcileColEnding: 'Clôture',
    reconcileColServiceCharge: 'Frais de service',
    reconcileColInterest: 'Intérêts',
    reconcileColCompleted: 'Terminé',
    reconcileColActions: 'Actions',

    reconcileSessionStatement: 'Relevé du {date}',
    reconcileSessionEnding: 'Clôture {amount}',
    reconcilePanePayments: 'Chèques et paiements',
    reconcilePaneDeposits: 'Dépôts et autres crédits',
    reconcileColMark: 'Cocher',
    reconcileColDate: 'Date',
    reconcileColEntry: 'Écriture',
    reconcileColMemo: 'Mémo',
    reconcileColPaymentMethod: 'Mode de paiement',
    reconcileColAmount: 'Montant',
    reconcilePaymentMethodCheque: 'Chèque',
    reconcileMarkedTitle: 'Coché',
    reconcileClickToMark: 'Cliquer pour cocher',
    reconcilePaneEmpty: 'Rien à rapprocher de ce côté.',
    reconcileDetailPaneEmpty: 'Rien de rapproché de ce côté.',
    reconcileSubtotal: 'Sous-total',

    reconcilePaymentsMarked: 'Paiements cochés',
    reconcileDepositsMarked: 'Dépôts cochés',
    reconcileServiceAndInterest: 'Frais de service / Intérêts',

    reconcileDetailHeading: 'Rapprochement #{id}',
    reconcileStatusCompleted: 'Terminé',
    reconcileStatusInProgress: 'En cours',
    reconcileCompletedLabel: 'Terminé',
    reconcileItemsCleared: 'Éléments rapprochés',
    reconcileItemsClearedSummary: '{deposits} dépôts · {payments} paiements',

    reconcileConfirmCancel:
      'Annuler ce rapprochement en cours? Les écritures de frais de service ou d’intérêts déjà comptabilisées seront extournées.',
    reconcileConfirmUndo:
      'Annuler le dernier rapprochement terminé? Ses lignes seront décochées et les écritures de frais de service ou d’intérêts seront extournées.',
    reconcileConfirmYesCancel: 'Oui, annuler le rapprochement',
    reconcileConfirmYesUndo: 'Oui, annuler le rapprochement',

    reconcileStartedToast: 'Rapprochement commencé.',
    reconcileDetailsUpdatedToast: 'Détails du rapprochement mis à jour.',
    reconcileCompletedToast: 'Rapprochement terminé.',
    reconcileCancelledToast: 'Rapprochement annulé.',
    reconcileUndoneToast: 'Dernier rapprochement annulé.',

    reconcileErrRequiredDate: 'Saisissez une date de relevé valide (AAAA-MM-JJ).',
    reconcileErrInvalidEndingBalance: 'Saisissez un solde de clôture valide.',
    reconcileErrInvalidBeginningBalance: 'Saisissez un solde d’ouverture valide.',
    reconcileErrInvalidServiceCharge: 'Saisissez un montant positif valide pour les frais de service.',
    reconcileErrServiceChargeAccount: 'Choisissez un compte pour les frais de service.',
    reconcileErrServiceChargeDate: 'Saisissez une date valide pour les frais de service.',
    reconcileErrInvalidInterest: 'Saisissez un montant positif valide pour les intérêts gagnés.',
    reconcileErrInterestAccount: 'Choisissez un compte pour les intérêts gagnés.',
    reconcileErrInterestDate: 'Saisissez une date valide pour les intérêts gagnés.',
  },
} as const

export type BankReconciliationMessageKey = keyof typeof bankReconciliationMessages.en
