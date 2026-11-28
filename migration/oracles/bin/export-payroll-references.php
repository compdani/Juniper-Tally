<?php

declare(strict_types=1);

use App\Services\Payroll\Calculators\CppCalculator;
use App\Services\Payroll\Calculators\EiCalculator;
use App\Services\Payroll\Calculators\IncomeTaxCalculator;
use App\Services\Payroll\Calculators\QpipCalculator;
use App\Services\Payroll\Data\EarningsBreakdown;
use App\Services\Payroll\Data\EmployeePayrollContext;
use App\Services\Payroll\PayrollDeductionEngine;
use App\Support\Payroll\Constants\PayrollConstantsRepository;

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
spl_autoload_register(static function (string $class) use ($root): void {
    if (str_starts_with($class, 'App\\')) {
        require_once $root.'/app/'.str_replace('\\', '/', substr($class, 4)).'.php';
    }
});

// These dataset cases only parse and format dates. Use the real Carbon when
// installed, or provide just the date surface exercised by these fixtures.
if (is_file($root.'/vendor/autoload.php')) {
    require_once $root.'/vendor/autoload.php';
} else {
    interface OraclePayrollDate
    {
        public function format(string $format): string;
    }

    class OraclePayrollDateTime extends DateTimeImmutable implements OraclePayrollDate
    {
        public static function parse(string|self $date): self
        {
            return $date instanceof self ? $date : new self($date);
        }
    }

    class_alias(OraclePayrollDate::class, 'Carbon\\CarbonInterface');
    class_alias(OraclePayrollDateTime::class, 'Carbon\\CarbonImmutable');
}

$engine = new PayrollDeductionEngine(
    new PayrollConstantsRepository,
    new CppCalculator,
    new EiCalculator,
    new IncomeTaxCalculator,
    new QpipCalculator,
);
$components = [
    'CppEmployeeCents', 'Cpp2EmployeeCents', 'EiEmployeeCents',
    'QppEmployeeCents', 'Qpp2EmployeeCents', 'QpipEmployeeCents',
    'FederalTaxCents', 'ProvincialTaxCents', 'QuebecTaxCents',
    'CppEmployerCents', 'Cpp2EmployerCents', 'EiEmployerCents',
    'QppEmployerCents', 'Qpp2EmployerCents', 'QpipEmployerCents',
    'TaxablePensionableUsedCents', 'InsurableUsedCents', 'QpipInsurableUsedCents',
];

$rows = [];
foreach (App\Services\Payroll\Verification\PayrollVerificationDataset::checks() as $check) {
    $row = get_object_vars($check);
    unset($row['label'], $row['notes'], $row['source']);
    $row['ytd'] = array_filter(get_object_vars($check->ytd), fn (int $cents) => $cents !== 0);
    $gross = $check->grossPerPeriodCents;
    $result = $engine->compute(
        new EmployeePayrollContext(
            province: $check->province,
            payPeriodsPerYear: $check->frequency->periodsPerYear(),
            payDate: Carbon\CarbonImmutable::parse($check->payDate),
            federalClaimCents: $check->federalClaimCents,
            provincialClaimCents: $check->provincialClaimCents,
        ),
        new EarningsBreakdown($gross, $gross, $gross, $gross),
        $check->ytd,
    );
    foreach ($components as $component) {
        $key = 'expected'.$component;
        $actual = $result->{lcfirst($component)};
        if (isset($row[$key]) && $row[$key] !== $actual) {
            throw new RuntimeException("{$check->id} {$key}: published {$row[$key]}, Laravel {$actual}");
        }
        $row[$key] = $actual;
    }
    $row = array_filter($row, fn (mixed $value) => $value !== null && $value !== []);
    $rows[] = json_encode($row, JSON_UNESCAPED_UNICODE | JSON_THROW_ON_ERROR);
}

echo "[\n    ".implode(",\n    ", $rows)."\n]\n";
