# SimpleSAMLphp as an identity provider for the tests (scripts/ssotest.sh), with two people. It takes
# dcimsum's metadata at /register.php, as an admin of it would put it into its files.
FROM php:8.3-apache
ADD --checksum=sha256:b99ae702f1af5b0645e13ddecf11e7e9954e24988d30c4e34014327d81e55dc3 \
    https://github.com/simplesamlphp/simplesamlphp/releases/download/v2.5.6/simplesamlphp-2.5.6-full.tar.gz /tmp/ssp.tar.gz
RUN mkdir /var/simplesamlphp && tar -xzf /tmp/ssp.tar.gz -C /var/simplesamlphp --strip-components=1 && rm /tmp/ssp.tar.gz \
 && cd /var/simplesamlphp && cp config/config.php.dist config/config.php && mkdir -p cert \
 && openssl req -x509 -newkey rsa:3072 -nodes -days 365 -subj /CN=sso.example.com -keyout cert/server.pem -out cert/server.crt 2>/dev/null \
 && echo 'Alias /simplesaml /var/simplesamlphp/public\n<Directory /var/simplesamlphp/public>\nRequire all granted\n</Directory>' > /etc/apache2/conf-enabled/simplesaml.conf
COPY config-more.php authsources.php /var/simplesamlphp/config/
COPY saml20-idp-hosted.php /var/simplesamlphp/metadata/
COPY register.php /var/www/html/
# A file that is written anew counts at once.
RUN echo 'opcache.enable=0' > /usr/local/etc/php/conf.d/no-opcache.ini \
 && cat /var/simplesamlphp/config/config-more.php >> /var/simplesamlphp/config/config.php \
 && mkdir -p /var/cache/simplesamlphp && chown -R www-data /var/simplesamlphp /var/cache/simplesamlphp
