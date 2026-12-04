<?php
/**
 * Plugin Name: Hostashi page cache
 * Description: Empties the page cache of this site in Hostashi when its content changes. Hostashi manages this file and replaces it when it differs.
 * Author: Maki IT
 * License: GPL-2.0-or-later
 * License URI: https://www.gnu.org/licenses/gpl-2.0.html
 *
 * SPDX-FileCopyrightText: 2026 Maki IT
 * SPDX-License-Identifier: GPL-2.0-or-later
 *
 * This file only marks a change: at the end of a request that changed
 * content, it writes a signal file in the site's home. Hostashi watches
 * that file and empties the site's page cache. It reads no settings,
 * sends nothing anywhere and adds nothing to the admin pages.
 */

defined( 'ABSPATH' ) || exit;

if ( ! class_exists( 'Hostashi_Page_Cache' ) ) {
	final class Hostashi_Page_Cache {
		const SIGNAL = '%%SIGNAL%%';

		private static $changed = false;

		public static function boot() {
			add_action( 'transition_post_status', array( __CLASS__, 'post_status' ), 10, 3 );
			add_action( 'deleted_post', array( __CLASS__, 'mark' ) );
			add_action( 'comment_post', array( __CLASS__, 'new_comment' ), 10, 2 );
			add_action( 'wp_set_comment_status', array( __CLASS__, 'mark' ) );
			add_action( 'edit_comment', array( __CLASS__, 'mark' ) );
			add_action( 'created_term', array( __CLASS__, 'mark' ) );
			add_action( 'edited_term', array( __CLASS__, 'mark' ) );
			add_action( 'delete_term', array( __CLASS__, 'mark' ) );
			add_action( 'wp_update_nav_menu', array( __CLASS__, 'mark' ) );
			add_action( 'update_option_sidebars_widgets', array( __CLASS__, 'mark' ) );
			add_action( 'customize_save_after', array( __CLASS__, 'mark' ) );
			add_action( 'switch_theme', array( __CLASS__, 'mark' ) );
			add_action( 'upgrader_process_complete', array( __CLASS__, 'mark' ) );
			// Plugins and themes change what every page shows.
			add_action( 'activated_plugin', array( __CLASS__, 'mark' ) );
			add_action( 'deactivated_plugin', array( __CLASS__, 'mark' ) );
			add_action( 'deleted_plugin', array( __CLASS__, 'mark' ) );
			add_action( 'deleted_theme', array( __CLASS__, 'mark' ) );
			// The file editor saves through Ajax, or through a form
			// without JavaScript.
			add_action( 'wp_ajax_edit-theme-plugin-file', array( __CLASS__, 'mark' ), 0 );
			add_action( 'load-plugin-editor.php', array( __CLASS__, 'mark_post' ) );
			add_action( 'load-theme-editor.php', array( __CLASS__, 'mark_post' ) );
			// Settings pages: site title, reading, permalinks, and the
			// settings of plugins that use options.php.
			add_action( 'load-options.php', array( __CLASS__, 'mark_post' ) );
			add_action( 'load-options-permalink.php', array( __CLASS__, 'mark_post' ) );
			add_action( 'shutdown', array( __CLASS__, 'signal' ) );
		}

		// A post counts when it is or was public: drafts, autosaves and
		// revisions change nothing a visitor sees.
		public static function post_status( $new_status, $old_status, $post ) {
			if ( wp_is_post_revision( $post ) || wp_is_post_autosave( $post ) ) {
				return;
			}
			if ( 'publish' === $new_status || 'publish' === $old_status ) {
				self::mark();
			}
		}

		public static function new_comment( $comment_id, $approved ) {
			if ( 1 === $approved || '1' === $approved ) {
				self::mark();
			}
		}

		public static function mark() {
			self::$changed = true;
		}

		// Only a sent form saves; opening the page changes nothing.
		public static function mark_post() {
			if ( isset( $_SERVER['REQUEST_METHOD'] ) && 'POST' === $_SERVER['REQUEST_METHOD'] ) {
				self::mark();
			}
		}

		// Once per request, at its end.
		public static function signal() {
			if ( ! self::$changed ) {
				return;
			}
			self::$changed = false;
			$dir = dirname( self::SIGNAL );
			if ( ! is_dir( $dir ) ) {
				@mkdir( $dir, 0700 );
			}
			@file_put_contents( self::SIGNAL, (string) time() . "\n" );
		}
	}

	Hostashi_Page_Cache::boot();
}
