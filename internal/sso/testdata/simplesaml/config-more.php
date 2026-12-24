
$config['baseurlpath'] = 'simplesaml/';
$config['secretsalt'] = 'made-up-salt-for-the-tests';
$config['auth.adminpassword'] = 'made-up-password-for-the-tests';
$config['enable.saml20-idp'] = true;
$config['module.enable'] = ['core' => true, 'saml' => true, 'exampleauth' => true, 'admin' => true];
$config['session.cookie.secure'] = false;
$config['session.cookie.samesite'] = null;
$config['logging.handler'] = 'errorlog';
