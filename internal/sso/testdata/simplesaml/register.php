<?php
// Puts the metadata of an application, as it is posted, among those that the identity provider knows: what
// the converter on its admin page gives, with what ?set says besides (JSON).
require '/var/simplesamlphp/src/_autoload.php';
$found = \SimpleSAML\Metadata\SAMLParser::parseString(file_get_contents('php://input'))->getMetadata20SP();
unset($found['entityDescriptor'], $found['expire']);
$found = array_merge($found, json_decode($_GET['set'] ?? '{}', true));
file_put_contents('/var/simplesamlphp/metadata/saml20-sp-remote.php', "<?php\n\$metadata[" . var_export($found['entityid'], true) . '] = ' . var_export($found, true) . ";\n");
echo 'registered ', $found['entityid'], "\n";
