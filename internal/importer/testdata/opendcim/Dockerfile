# openDCIM 26.01, its last release, as it is installed on a LAMP server: PHP under Apache, with the
# release's files in the web root. It is built only to record what its API answers (fill.sh, then
# the live test in opendcim_live_test.go); see README.md.
FROM php:8.3-apache

# The extensions openDCIM's own check (preflight.inc.php) asks for: PDO for MySQL, gd for its
# pictures, gettext for its words and zip for its spreadsheets.
RUN apt-get update \
 && apt-get install -y --no-install-recommends libpng-dev libjpeg62-turbo-dev libfreetype6-dev libzip-dev \
 && docker-php-ext-configure gd --with-jpeg --with-freetype \
 && docker-php-ext-install -j4 pdo_mysql gd gettext zip \
 && a2enmod rewrite \
 && rm -rf /var/lib/apt/lists/*

# The release as GitHub serves it for the tag, checked against the sum it had when the answers were
# recorded, so that a rebuild installs the same files. 26.01 by default; compose.yaml also builds
# 23.04, whose installer makes the database that 26.01's then upgrades (see README.md).
ARG OPENDCIM=26.01
ARG SHA256=70ca5f944e2cff132702e4e27b4a7265dd4caf3852808449ee76b12a8ab66266
RUN curl -fsSL -o /tmp/opendcim.tgz "https://api.github.com/repos/opendcim/openDCIM/tarball/$OPENDCIM" \
 && echo "$SHA256  /tmp/opendcim.tgz" | sha256sum -c - \
 && tar -xzf /tmp/opendcim.tgz -C /var/www/html --strip-components=1 \
 && rm /tmp/opendcim.tgz \
 && cp /var/www/html/db.inc.php-dist /var/www/html/db.inc.php \
 && mkdir -p /var/www/html/assets/drawings /var/www/html/assets/pictures \
 && chown -R www-data:www-data /var/www/html

# PHP as a production server has it: errors go to the log and not into the answers.
RUN cp "$PHP_INI_DIR/php.ini-production" "$PHP_INI_DIR/php.ini"

# The web server signs people in, which is openDCIM's default (AUTHENTICATION "Apache"), with two
# made-up accounts: dcim, the first admin, and reader, who may read and nothing else. Started with
# -DKEYS it lets every request through, for openDCIM's own sign-in, under which the API takes a
# user's API key.
COPY site.conf /etc/apache2/sites-available/000-default.conf
RUN htpasswd -bc /etc/apache2/opendcim.htpasswd dcim dcim-admin-2601 \
 && htpasswd -b /etc/apache2/opendcim.htpasswd reader reader-2601

# The script that fills it, run in a container of this image on the same network.
COPY fill.sh /fill.sh
