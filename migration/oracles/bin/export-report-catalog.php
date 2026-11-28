#!/usr/bin/env php
<?php

declare(strict_types=1);

// ReportCatalog::definitions uses Laravel's translator; this snapshot uses the
// source English messages and needs neither a database nor Composer.
function __(string $message): string
{
    return $message;
}

$root = dirname(__DIR__, 3);
require $root.'/app/Support/Reporting/ReportCatalog.php';

$definitions = (new ReflectionMethod(App\Support\Reporting\ReportCatalog::class, 'definitions'))->invoke(null);
$routes = file_get_contents($root.'/routes/web.php').file_get_contents($root.'/routes/settings.php');
foreach ($definitions as &$category) {
    foreach ($category['reports'] as &$report) {
        $route = preg_quote($report['route'], '~');
        if (preg_match_all("~Route::[a-zA-Z]+\\('([^']+)'(?:(?!Route::|;).)*?->name\\('{$route}'\\)~s", $routes, $matches) !== 1) {
            throw new RuntimeException("Expected one Laravel path for {$report['route']}");
        }
        $path = trim($matches[1][0], '/');
        $report['path'] = '/'.$path;
    }
    unset($report);
}
unset($category);

echo json_encode($definitions, JSON_THROW_ON_ERROR | JSON_PRETTY_PRINT | JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES), PHP_EOL;
