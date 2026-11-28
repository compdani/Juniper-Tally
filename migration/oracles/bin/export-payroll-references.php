<?php

declare(strict_types=1);

// The dataset uses these Laravel helpers only to format labels.
function __(string $label): string
{
    return $label;
}

function app(): object
{
    return new class
    {
        public function getLocale(): string
        {
            return 'en';
        }
    };
}

$root = dirname(__DIR__, 3);
foreach ([
    'app/Enums/PayFrequency.php',
    'app/Support/Money.php',
    'app/Services/Payroll/Data/YtdTotals.php',
    'app/Services/Payroll/Verification/PayrollCheck.php',
    'app/Services/Payroll/Verification/PayrollVerificationDataset.php',
] as $source) {
    require_once $root.'/'.$source;
}

$rows = [];
foreach (App\Services\Payroll\Verification\PayrollVerificationDataset::checks() as $check) {
    $row = get_object_vars($check);
    unset($row['label'], $row['notes'], $row['source']);
    $row['ytd'] = array_filter(get_object_vars($check->ytd), fn (int $cents) => $cents !== 0);
    $row = array_filter($row, fn (mixed $value) => $value !== null && $value !== []);
    $rows[] = json_encode($row, JSON_UNESCAPED_UNICODE | JSON_THROW_ON_ERROR);
}

echo "[\n    ".implode(",\n    ", $rows)."\n]\n";
